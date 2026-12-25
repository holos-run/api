// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Algorithms are the signature algorithms a record may be signed with, the
// allowlist of Sign and Verify. `none` and the HMAC algorithms are not in
// it.
var Algorithms = []jose.SignatureAlgorithm{
	jose.EdDSA,
	jose.ES256, jose.ES384, jose.ES512,
	jose.RS256, jose.RS384, jose.RS512,
	jose.PS256, jose.PS384, jose.PS512,
}

// TokenType is the JWS header `typ` of a record.
const TokenType = "JWT"

// Sign signs the claims with key and returns the record, a JWT in JWS
// compact serialization. key must be a private key with a KeyID, which
// becomes the header's `kid`, and an Algorithm from Algorithms. Claims that
// fail ValidateShape are refused; Sign does not look at the clock.
func Sign(c Claims, key jose.JSONWebKey) (string, error) {
	if err := c.ValidateShape(); err != nil {
		return "", err
	}
	if key.KeyID == "" {
		return "", errors.New("delegation: the signing key has no key id")
	}
	alg := jose.SignatureAlgorithm(key.Algorithm)
	if !slices.Contains(Algorithms, alg) {
		return "", fmt.Errorf("delegation: algorithm %q is not allowed", key.Algorithm)
	}
	if key.IsPublic() {
		return "", errors.New("delegation: the signing key is a public key")
	}
	if key.Use != "" && key.Use != "sig" {
		return "", fmt.Errorf("delegation: the signing key's use is %q, not sig", key.Use)
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("delegation: %w", err)
	}
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: alg, Key: &key},
		(&jose.SignerOptions{}).WithType(TokenType),
	)
	if err != nil {
		return "", fmt.Errorf("delegation: %w", err)
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		return "", fmt.Errorf("delegation: %w", err)
	}
	return jws.CompactSerialize()
}

// KeySet finds the public keys that may have signed a record by their key
// id. *jose.JSONWebKeySet, the console's JWKS, is one.
type KeySet interface {
	Key(kid string) []jose.JSONWebKey
}

// VerifyOptions says what Verify expects of a record.
type VerifyOptions struct {
	// Issuer is the console's issuer URL. The record's iss must equal it
	// byte for byte.
	Issuer string
	// Audience is this cluster's identifier. The record's aud must equal
	// it.
	Audience string
	// Purposes are the purposes the verifier accepts at this point, at
	// least one. The broker accepts contract write, first write and
	// contract delete at an object's key, owner change alone at an owners
	// key, claim and release at a placement key, and first write alone in
	// a claim's first write; the authenticator's backend for writes
	// accepts contract write and contract delete, and its first-write
	// backend first write alone. Every record is a bearer token at the
	// authenticator, so its backend and admission must also enforce the
	// purpose against the verb.
	Purposes []Purpose
	// Now is the verifier's clock. Zero means time.Now.
	Now time.Time
}

// Verify checks a record and returns its claims. It checks, in order: that
// the record is one compact JWS signed with an algorithm of Algorithms by a
// key of keys that its `kid` names, whose own algorithm, when set, is the
// header's; that the payload is a JSON object of the record's claims and
// nothing else, each claim once and spelled exactly; that iss is
// opts.Issuer byte for byte, aud is opts.Audience and the purpose is one of
// opts.Purposes; and Validate at opts.Now.
//
// The error wraps ErrBadSignature, ErrInvalidRecord, ErrWrongIssuer,
// ErrWrongAudience, ErrPurposeMismatch or ErrExpired, which Reason maps to
// an Answer reason.
func Verify(token string, keys KeySet, opts VerifyOptions) (Claims, error) {
	if opts.Issuer == "" || opts.Audience == "" || len(opts.Purposes) == 0 {
		return Claims{}, errors.New("delegation: VerifyOptions needs an issuer, an audience and at least one purpose")
	}
	for _, p := range opts.Purposes {
		if !p.Valid() {
			return Claims{}, fmt.Errorf("delegation: VerifyOptions names purpose %q, which is not known", p)
		}
	}
	if keys == nil {
		return Claims{}, errors.New("delegation: no key set")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}

	jws, err := jose.ParseSignedCompact(token, Algorithms)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrBadSignature, err)
	}
	if len(jws.Signatures) != 1 {
		return Claims{}, fmt.Errorf("%w: %d signatures", ErrBadSignature, len(jws.Signatures))
	}
	header := jws.Signatures[0].Header
	if header.KeyID == "" {
		return Claims{}, fmt.Errorf("%w: the header has no kid", ErrBadSignature)
	}
	var payload []byte
	for _, k := range keys.Key(header.KeyID) {
		if (k.Algorithm != "" && k.Algorithm != header.Algorithm) || (k.Use != "" && k.Use != "sig") {
			continue
		}
		pub := k.Public()
		if !pub.Valid() {
			continue
		}
		if p, err := jws.Verify(pub); err == nil {
			payload = p
			break
		}
	}
	if payload == nil {
		return Claims{}, fmt.Errorf("%w: no key with kid %q verifies it", ErrBadSignature, header.KeyID)
	}

	if err := checkClaimKeys(payload); err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidRecord, err)
	}
	var c Claims
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidRecord, err)
	}
	if dec.More() {
		return Claims{}, fmt.Errorf("%w: data after the claims", ErrInvalidRecord)
	}

	if c.Issuer != opts.Issuer {
		return Claims{}, fmt.Errorf("%w: %q", ErrWrongIssuer, c.Issuer)
	}
	if c.Audience != opts.Audience {
		return Claims{}, fmt.Errorf("%w: %q", ErrWrongAudience, c.Audience)
	}
	if !slices.Contains(opts.Purposes, c.Purpose) {
		return Claims{}, fmt.Errorf("%w: %q, presented for %q", ErrPurposeMismatch, c.Purpose, opts.Purposes)
	}
	if err := c.Validate(now); err != nil {
		return Claims{}, err
	}
	return c, nil
}

// claimNames are the only keys a record's payload may hold.
var claimNames = map[string]bool{
	ClaimIssuer: true, ClaimAudience: true, ClaimSubject: true, ClaimEmail: true,
	ClaimEmailVerified: true, ClaimGroups: true, ClaimPurpose: true, ClaimProject: true,
	ClaimPlacement: true, ClaimAPIGroup: true, ClaimKind: true, ClaimName: true,
	ClaimRequestID: true, ClaimJWTID: true, ClaimIssuedAt: true, ClaimExpiry: true,
	ClaimOwners: true, ClaimOwnersGeneration: true, ClaimPlacementGeneration: true, ClaimAdopt: true,
	ClaimEditors: true, ClaimViewers: true, ClaimDisplayName: true, ClaimDescription: true,
	ClaimEnabledCapabilities: true, ClaimHostApprovals: true, ClaimLimits: true, ClaimStops: true, ClaimStopLifts: true,
	ClaimModelShares: true, ClaimPathApprovals: true, ClaimAccessApprovals: true,
}

// checkClaimKeys refuses a payload that is not one JSON object, or whose
// top-level keys are not exactly claim names, each at most once.
// encoding/json matches keys without regard to case and lets the last
// repeat win, while the authenticator maps the exact key, so either would
// let the two read different values.
func checkClaimKeys(payload []byte) error {
	dec := json.NewDecoder(bytes.NewReader(payload))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("the payload is not a JSON object")
	}
	seen := make(map[string]bool)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := tok.(string)
		if !ok {
			return errors.New("the payload is not a JSON object")
		}
		if !claimNames[key] {
			return fmt.Errorf("claim %q is not a claim of a record", key)
		}
		if seen[key] {
			return fmt.Errorf("claim %q appears twice", key)
		}
		seen[key] = true
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("data after the claims")
	}
	return nil
}
