// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package brokerauth signs and verifies the one HTTPS request a cluster's
// broker makes of the console, holos.console.v1.PlacementService
// .MintSeedToken. The broker signs the request with its site key, the
// ed25519 NATS user key it enrolled with, and the console verifies it, so
// both compute the same bytes.
//
// The request carries three headers: HeaderKey, the broker's NATS user
// public key, such as `UD2K...`; HeaderTimestamp, the broker's clock in
// whole seconds since the epoch, in decimal; and HeaderSignature, the
// ed25519 signature of CanonicalString in unpadded base64url. The console
// accepts a timestamp within Window of its own clock, refuses a signature
// it has already accepted within the window, and then checks that the key
// is the current broker key of the placement's cluster.
package brokerauth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nkeys"
)

const (
	// HeaderKey holds the broker's NATS user public key.
	HeaderKey = "Holos-Broker-Key"
	// HeaderTimestamp holds the broker's clock when it signed, in whole
	// seconds since the epoch, in decimal.
	HeaderTimestamp = "Holos-Broker-Timestamp"
	// HeaderSignature holds the ed25519 signature of CanonicalString, in
	// unpadded base64url.
	HeaderSignature = "Holos-Broker-Signature"
	// Context is the first line of CanonicalString. It keeps a signature
	// over a request from being read as a signature over anything else.
	Context = "holos-broker-request-v1"
	// Window is how far a request's timestamp may be from the console's
	// clock, either way.
	Window = 60 * time.Second
)

// The errors Verify wraps. The console refuses each with UNAUTHENTICATED.
var (
	// ErrUnsigned: a header is missing or malformed.
	ErrUnsigned = errors.New("broker request is not signed")
	// ErrBadSignature: the signature does not verify with the key.
	ErrBadSignature = errors.New("broker request signature does not verify")
	// ErrStale: the timestamp is more than Window from the verifier's
	// clock.
	ErrStale = errors.New("broker request timestamp is outside the window")
)

// CanonicalString returns the bytes a broker signs: five lines joined by
// `\n`, with no newline at the end. They are Context, the HTTP method in
// upper case, the request's URL path as sent without its query, the
// timestamp in decimal, and the SHA-256 of the body in lowercase hex.
func CanonicalString(method, path string, timestamp int64, body []byte) string {
	sum := sha256.Sum256(body)
	return strings.Join([]string{
		Context,
		strings.ToUpper(method),
		path,
		strconv.FormatInt(timestamp, 10),
		hex.EncodeToString(sum[:]),
	}, "\n")
}

// Sign signs a request with the broker's NATS user key at now, and returns
// the three headers to add to it.
func Sign(kp nkeys.KeyPair, method, path string, body []byte, now time.Time) (http.Header, error) {
	pub, err := kp.PublicKey()
	if err != nil {
		return nil, fmt.Errorf("brokerauth: %w", err)
	}
	if !nkeys.IsValidPublicUserKey(pub) {
		return nil, fmt.Errorf("brokerauth: %q is not a NATS user key", pub)
	}
	ts := now.Unix()
	sig, err := kp.Sign([]byte(CanonicalString(method, path, ts, body)))
	if err != nil {
		return nil, fmt.Errorf("brokerauth: %w", err)
	}
	h := make(http.Header)
	h.Set(HeaderKey, pub)
	h.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(sig))
	return h, nil
}

// Verify checks a request's headers against its method, path and body at
// now, and returns the broker's NATS user public key. The caller must then
// refuse a signature it already accepted within Window, and check that the
// key is the current broker key of the placement's cluster. The error
// wraps ErrUnsigned, ErrStale or ErrBadSignature.
func Verify(h http.Header, method, path string, body []byte, now time.Time) (string, error) {
	pub := h.Get(HeaderKey)
	if !nkeys.IsValidPublicUserKey(pub) {
		return "", fmt.Errorf("%w: %s is not a NATS user key", ErrUnsigned, HeaderKey)
	}
	tsText := h.Get(HeaderTimestamp)
	ts, err := strconv.ParseInt(tsText, 10, 64)
	if err != nil || ts <= 0 || strconv.FormatInt(ts, 10) != tsText {
		return "", fmt.Errorf("%w: %s %q is not seconds since the epoch", ErrUnsigned, HeaderTimestamp, tsText)
	}
	sig, err := base64.RawURLEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) == 0 {
		return "", fmt.Errorf("%w: %s is not unpadded base64url", ErrUnsigned, HeaderSignature)
	}
	if d := now.Sub(time.Unix(ts, 0)); d > Window || d < -Window {
		return "", fmt.Errorf("%w: %s from the verifier's clock", ErrStale, d)
	}
	kp, err := nkeys.FromPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnsigned, err)
	}
	if err := kp.Verify([]byte(CanonicalString(method, path, ts, body)), sig); err != nil {
		return "", fmt.Errorf("%w: %w", ErrBadSignature, err)
	}
	return pub, nil
}
