// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package brokerupdate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

var issued = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

func update() *consolev1.EmergencyUpdate {
	return &consolev1.EmergencyUpdate{
		UpdateId:         "0f8b5c2e-1a3d-4e5f-9a0b-1c2d3e4f5a6b",
		Image:            "ghcr.io/holos-run/holos-broker",
		ImageDigest:      "sha256:" + strings.Repeat("0f", 32),
		Version:          "v0.7.2",
		ReplacesVersions: []string{"v0.7.0", "v0.7.1"},
		IssueTime:        timestamppb.New(issued),
		ExpireTime:       timestamppb.New(issued.Add(24 * time.Hour)),
		Reason:           "HOLOS-2026-1",
	}
}

func key(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

func pub(k ed25519.PrivateKey) ed25519.PublicKey { return k.Public().(ed25519.PublicKey) }

func TestSignVerify(t *testing.T) {
	d, err := Sign(update(), key(1))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(d, pub(key(2)), pub(key(1)))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got, update()) {
		t.Errorf("Verify = %v, want %v", got, update())
	}
	if got, err := Read(d); err != nil || !proto.Equal(got, update()) {
		t.Errorf("Read = %v, %v", got, err)
	}
	if Expired(got, issued.Add(24*time.Hour-time.Second)) || !Expired(got, issued.Add(24*time.Hour)) {
		t.Error("an update expires at its expire_time")
	}
}

func TestVerifyRefuses(t *testing.T) {
	good, err := Sign(update(), key(1))
	if err != nil {
		t.Fatal(err)
	}
	other := update()
	other.Version = "v0.7.3"
	swapped, err := Sign(other, key(1))
	if err != nil {
		t.Fatal(err)
	}
	edit := func(f func(d *consolev1.EmergencyUpdateDirective)) *consolev1.EmergencyUpdateDirective {
		d := proto.Clone(good).(*consolev1.EmergencyUpdateDirective)
		f(d)
		return d
	}
	replace := func(from, to string) *consolev1.EmergencyUpdateDirective {
		return edit(func(d *consolev1.EmergencyUpdateDirective) {
			if !bytes.Contains(d.SignatureBundle, []byte(from)) {
				t.Fatalf("the bundle holds no %q", from)
			}
			d.SignatureBundle = bytes.Replace(d.SignatureBundle, []byte(from), []byte(to), 1)
		})
	}
	payload := func(d *consolev1.EmergencyUpdateDirective) string { return base64.StdEncoding.EncodeToString(d.Update) }
	for name, tc := range map[string]struct {
		d    *consolev1.EmergencyUpdateDirective
		keys []ed25519.PublicKey
		want error
	}{
		"another key":         {good, []ed25519.PublicKey{pub(key(2))}, ErrBadSignature},
		"no key":              {good, nil, ErrBadSignature},
		"an empty key":        {good, []ed25519.PublicKey{nil}, ErrBadSignature},
		"empty":               {&consolev1.EmergencyUpdateDirective{}, nil, ErrInvalid},
		"another update":      {edit(func(d *consolev1.EmergencyUpdateDirective) { d.Update = swapped.Update }), nil, ErrInvalid},
		"no update":           {edit(func(d *consolev1.EmergencyUpdateDirective) { d.Update = nil }), nil, ErrInvalid},
		"another payloadType": {replace(PayloadType, "application/vnd.in-toto+json"), nil, ErrInvalid},
		"another media type":  {replace(BundleMediaType, "text/plain"), nil, ErrInvalid},
		"no signature":        {replace(`"signatures":[{`, `"signatures":[],"x":[{`), nil, ErrInvalid},
		"too large":           {edit(func(d *consolev1.EmergencyUpdateDirective) { d.Update = make([]byte, MaxDirectiveBytes) }), nil, ErrInvalid},
		// The update and the payload are both another one's, so only the
		// signature is wrong.
		"another update, both": {func() *consolev1.EmergencyUpdateDirective {
			d := replace(payload(good), payload(swapped))
			d.Update = swapped.Update
			return d
		}(), nil, ErrBadSignature},
	} {
		t.Run(name, func(t *testing.T) {
			keys := tc.keys
			if tc.want == ErrInvalid || name == "another update, both" {
				keys = []ed25519.PublicKey{pub(key(1))}
			}
			if u, err := Verify(tc.d, keys...); !errors.Is(err, tc.want) || u != nil {
				t.Errorf("Verify = %v, %v; want %v", u, err, tc.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	for name, f := range map[string]func(u *consolev1.EmergencyUpdate){
		"update_id":          func(u *consolev1.EmergencyUpdate) { u.UpdateId = "1" },
		"image with a tag":   func(u *consolev1.EmergencyUpdate) { u.Image += ":v1" },
		"digest":             func(u *consolev1.EmergencyUpdate) { u.ImageDigest = "sha256:0F" },
		"version":            func(u *consolev1.EmergencyUpdate) { u.Version = "0.7.2" },
		"no replaces":        func(u *consolev1.EmergencyUpdate) { u.ReplacesVersions = nil },
		"replaces itself":    func(u *consolev1.EmergencyUpdate) { u.ReplacesVersions = []string{u.Version} },
		"replaces malformed": func(u *consolev1.EmergencyUpdate) { u.ReplacesVersions = []string{"dev"} },
		"no expiry":          func(u *consolev1.EmergencyUpdate) { u.ExpireTime = nil },
		"expired at issue":   func(u *consolev1.EmergencyUpdate) { u.ExpireTime = u.IssueTime },
	} {
		t.Run(name, func(t *testing.T) {
			u := update()
			f(u)
			if err := Check(u); !errors.Is(err, ErrInvalid) {
				t.Errorf("Check = %v, want ErrInvalid", err)
			}
			if _, err := Sign(u, key(1)); !errors.Is(err, ErrInvalid) {
				t.Errorf("Sign = %v, want ErrInvalid", err)
			}
		})
	}
	u := update()
	u.Image = "quay.example.com:5000/mirror/holos_broker"
	if err := Check(u); err != nil {
		t.Error(err)
	}
}

func TestParsePublicKey(t *testing.T) {
	der, err := x509.MarshalPKIXPublicKey(pub(key(1)))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePublicKey(base64.StdEncoding.EncodeToString(der))
	if err != nil || !got.Equal(pub(key(1))) {
		t.Errorf("ParsePublicKey = %v, %v", got, err)
	}
	for _, s := range []string{"", "!", "AAAA"} {
		if _, err := ParsePublicKey(s); err == nil {
			t.Errorf("ParsePublicKey(%q) took it", s)
		}
	}
}
