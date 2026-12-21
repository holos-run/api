// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package brokerupdate signs and verifies the emergency update of a
// cluster's broker, holos.console.v1.EmergencyUpdateDirective.
//
// An offline Holos release key signs an EmergencyUpdate, which names one
// image by digest, the broker versions it replaces and an expiry. The
// console carries the directive to a broker's bucket and cannot make one.
// The broker verifies it with the release public key it trusts, and with no
// network call.
//
// The signature is a Sigstore bundle, in its JSON form, that holds a DSSE
// envelope of the payload type PayloadType and one ed25519 signature. It
// names its key by a hint, and carries no certificate and no transparency
// log entry, since the key is known beforehand and the broker cannot reach
// a log.
package brokerupdate

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

const (
	// PayloadType is the payload type of the DSSE envelope. The signature
	// covers it, so a signature the release key made for anything else is
	// not a directive.
	PayloadType = "application/vnd.holos.broker-emergency-update+protobuf"
	// BundleMediaType is the media type of the Sigstore bundle.
	BundleMediaType = "application/vnd.dev.sigstore.bundle.v0.3+json"
	// MaxDirectiveBytes is the most the two fields of a directive hold
	// together.
	MaxDirectiveBytes = 32 << 10
)

// The errors Verify wraps.
var (
	// ErrInvalid: the directive or its update is malformed.
	ErrInvalid = errors.New("emergency update directive is not valid")
	// ErrBadSignature: no signature of the bundle verifies with a trusted
	// key.
	ErrBadSignature = errors.New("emergency update directive is not signed by a trusted release key")
)

var (
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	imagePattern   = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9]+([._-]+[a-z0-9]+)*)+$`)
	digestPattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
)

// bundle is what a directive's Sigstore bundle holds, in the field names of
// its JSON form.
type bundle struct {
	MediaType            string               `json:"mediaType"`
	VerificationMaterial verificationMaterial `json:"verificationMaterial"`
	DSSEEnvelope         *envelope            `json:"dsseEnvelope"`
}

type verificationMaterial struct {
	PublicKey *publicKey `json:"publicKey,omitempty"`
}

type publicKey struct {
	Hint string `json:"hint"`
}

type envelope struct {
	Payload     []byte      `json:"payload"`
	PayloadType string      `json:"payloadType"`
	Signatures  []signature `json:"signatures"`
}

type signature struct {
	Sig   []byte `json:"sig"`
	KeyID string `json:"keyid,omitempty"`
}

// Check returns an error that wraps ErrInvalid unless every required field
// of u is set and well formed. It does not compare the expiry with a clock.
func Check(u *consolev1.EmergencyUpdate) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	switch {
	case !uuidPattern.MatchString(u.GetUpdateId()):
		return bad("update_id %q is not a UUID version 4 in lower case", u.GetUpdateId())
	case !imagePattern.MatchString(u.GetImage()):
		return bad("image %q is not a repository without a tag or digest", u.GetImage())
	case !digestPattern.MatchString(u.GetImageDigest()):
		return bad("image_digest %q is not sha256: and 64 lowercase hexadecimal digits", u.GetImageDigest())
	case !versionPattern.MatchString(u.GetVersion()):
		return bad("version %q is not a release such as v0.7.2", u.GetVersion())
	case len(u.GetReplacesVersions()) == 0:
		return bad("replaces_versions is empty")
	case slices.Contains(u.GetReplacesVersions(), u.GetVersion()):
		return bad("replaces_versions lists version %s itself", u.GetVersion())
	case !u.GetIssueTime().IsValid() || !u.GetExpireTime().IsValid():
		return bad("issue_time and expire_time must be set")
	case !u.GetIssueTime().AsTime().Before(u.GetExpireTime().AsTime()):
		return bad("expire_time is not after issue_time")
	}
	for _, v := range u.GetReplacesVersions() {
		if !versionPattern.MatchString(v) {
			return bad("replaces_versions holds %q, not a release such as v0.7.1", v)
		}
	}
	return nil
}

// Expired reports whether u's expire_time is at or before now.
func Expired(u *consolev1.EmergencyUpdate, now time.Time) bool {
	return !now.Before(u.GetExpireTime().AsTime())
}

// KeyID returns the hint a bundle names pub by: the base64 of the SHA-256
// of its PKIX form.
func KeyID(pub ed25519.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("brokerupdate: %w", err)
	}
	sum := sha256.Sum256(der)
	return base64.StdEncoding.EncodeToString(sum[:]), nil
}

// ParsePublicKey reads an ed25519 public key in its PKIX form in base64,
// the text between the lines of a PEM file, as a site sets it.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	der, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("brokerupdate: the public key is not base64: %w", err)
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("brokerupdate: the public key: %w", err)
	}
	pub, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("brokerupdate: the public key is %T, not ed25519", k)
	}
	return pub, nil
}

// Sign checks u and returns the directive that carries it, signed with key.
func Sign(u *consolev1.EmergencyUpdate, key ed25519.PrivateKey) (*consolev1.EmergencyUpdateDirective, error) {
	if err := Check(u); err != nil {
		return nil, err
	}
	payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(u)
	if err != nil {
		return nil, fmt.Errorf("brokerupdate: %w", err)
	}
	sig, err := key.Sign(nil, pae(PayloadType, payload), crypto.Hash(0))
	if err != nil {
		return nil, fmt.Errorf("brokerupdate: %w", err)
	}
	id, err := KeyID(key.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(bundle{
		MediaType:            BundleMediaType,
		VerificationMaterial: verificationMaterial{PublicKey: &publicKey{Hint: id}},
		DSSEEnvelope:         &envelope{Payload: payload, PayloadType: PayloadType, Signatures: []signature{{Sig: sig}}},
	})
	if err != nil {
		return nil, fmt.Errorf("brokerupdate: %w", err)
	}
	return &consolev1.EmergencyUpdateDirective{Update: payload, SignatureBundle: b}, nil
}

// Verify returns the update d carries, once one of the keys verifies its
// signature. It decodes nothing of the update before that. The caller then
// compares the expiry with its clock, with Expired, and its own version with
// replaces_versions. The error wraps ErrInvalid or ErrBadSignature.
func Verify(d *consolev1.EmergencyUpdateDirective, keys ...ed25519.PublicKey) (*consolev1.EmergencyUpdate, error) {
	env, err := open(d)
	if err != nil {
		return nil, err
	}
	msg := pae(PayloadType, d.GetUpdate())
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, msg, env.Signatures[0].Sig) {
			return decode(d)
		}
	}
	return nil, ErrBadSignature
}

// Read returns the update d carries without verifying its signature, for
// the console, which only delivers it and shows what it names. It checks the
// bundle's form as Verify does.
func Read(d *consolev1.EmergencyUpdateDirective) (*consolev1.EmergencyUpdate, error) {
	if _, err := open(d); err != nil {
		return nil, err
	}
	return decode(d)
}

// open reads d's bundle, and checks that its envelope is of PayloadType,
// carries d's update byte for byte, and has one signature.
func open(d *consolev1.EmergencyUpdateDirective) (*envelope, error) {
	if n := len(d.GetUpdate()) + len(d.GetSignatureBundle()); n > MaxDirectiveBytes {
		return nil, fmt.Errorf("%w: it holds %d bytes, more than %d", ErrInvalid, n, MaxDirectiveBytes)
	}
	var b bundle
	if err := json.Unmarshal(d.GetSignatureBundle(), &b); err != nil {
		return nil, fmt.Errorf("%w: the signature bundle: %w", ErrInvalid, err)
	}
	switch env := b.DSSEEnvelope; {
	case b.MediaType != BundleMediaType:
		return nil, fmt.Errorf("%w: the signature bundle's media type is %q, not %s", ErrInvalid, b.MediaType, BundleMediaType)
	case env == nil:
		return nil, fmt.Errorf("%w: the signature bundle holds no DSSE envelope", ErrInvalid)
	case env.PayloadType != PayloadType:
		return nil, fmt.Errorf("%w: the signature is over %q, not %s", ErrInvalid, env.PayloadType, PayloadType)
	case len(d.GetUpdate()) == 0 || !bytes.Equal(env.Payload, d.GetUpdate()):
		return nil, fmt.Errorf("%w: the signature is not over its update", ErrInvalid)
	case len(env.Signatures) != 1:
		return nil, fmt.Errorf("%w: it has %d signatures, not one", ErrInvalid, len(env.Signatures))
	default:
		return env, nil
	}
}

func decode(d *consolev1.EmergencyUpdateDirective) (*consolev1.EmergencyUpdate, error) {
	u := &consolev1.EmergencyUpdate{}
	if err := proto.Unmarshal(d.GetUpdate(), u); err != nil {
		return nil, fmt.Errorf("%w: the update: %w", ErrInvalid, err)
	}
	if err := Check(u); err != nil {
		return nil, err
	}
	return u, nil
}

// pae is DSSE's pre-authentication encoding, the bytes a signature covers.
func pae(payloadType string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString("DSSEv1 " + strconv.Itoa(len(payloadType)) + " " + payloadType + " " + strconv.Itoa(len(payload)) + " ")
	b.Write(payload)
	return b.Bytes()
}
