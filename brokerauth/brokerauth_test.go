// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package brokerauth

import (
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/nats-io/nkeys"
)

const testPath = "/holos.console.v1.PlacementService/MintSeedToken"

var testNow = time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)

func newUser(t *testing.T) nkeys.KeyPair {
	t.Helper()
	kp, err := nkeys.CreateUser()
	if err != nil {
		t.Fatal(err)
	}
	return kp
}

func TestCanonicalString(t *testing.T) {
	got := CanonicalString("post", "/p", 1766210400, []byte("{}"))
	want := "holos-broker-request-v1\nPOST\n/p\n1766210400\n" +
		"44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	kp := newUser(t)
	body := []byte(`{"name":"projects/checkout/placements/dev-east"}`)
	h, err := Sign(kp, "POST", testPath, body, testNow)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := kp.PublicKey()
	for _, skew := range []time.Duration{0, Window, -Window} {
		got, err := Verify(h, "POST", testPath, body, testNow.Add(skew))
		if err != nil || got != pub {
			t.Fatalf("skew %s: %q %v", skew, got, err)
		}
	}
}

func TestRefusals(t *testing.T) {
	kp := newUser(t)
	body := []byte(`{"name":"projects/checkout/placements/dev-east"}`)
	good, err := Sign(kp, "POST", testPath, body, testNow)
	if err != nil {
		t.Fatal(err)
	}
	other := newUser(t)
	otherPub, _ := other.PublicKey()
	server, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	serverPub, _ := server.PublicKey()
	with := func(k, v string) http.Header {
		h := good.Clone()
		if v == "" {
			h.Del(k)
		} else {
			h.Set(k, v)
		}
		return h
	}
	for _, tt := range []struct {
		name string
		h    http.Header
		path string
		body []byte
		now  time.Time
		want error
	}{
		{"another body", good, testPath, []byte(`{}`), testNow, ErrBadSignature},
		{"another path", good, "/v1/projects/checkout/placements/dev-east:mintSeedToken", body, testNow, ErrBadSignature},
		{"another key", with(HeaderKey, otherPub), testPath, body, testNow, ErrBadSignature},
		{"another timestamp", with(HeaderTimestamp, strconv.FormatInt(testNow.Unix()+1, 10)), testPath, body, testNow, ErrBadSignature},
		{"too old", good, testPath, body, testNow.Add(Window + time.Second), ErrStale},
		{"too new", good, testPath, body, testNow.Add(-Window - time.Second), ErrStale},
		{"no key", with(HeaderKey, ""), testPath, body, testNow, ErrUnsigned},
		{"a server key", with(HeaderKey, serverPub), testPath, body, testNow, ErrUnsigned},
		{"no timestamp", with(HeaderTimestamp, ""), testPath, body, testNow, ErrUnsigned},
		{"a padded timestamp", with(HeaderTimestamp, "0"+strconv.FormatInt(testNow.Unix(), 10)), testPath, body, testNow, ErrUnsigned},
		{"no signature", with(HeaderSignature, ""), testPath, body, testNow, ErrUnsigned},
		{"a padded signature", with(HeaderSignature, good.Get(HeaderSignature)+"=="), testPath, body, testNow, ErrUnsigned},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Verify(tt.h, "POST", tt.path, tt.body, tt.now); !errors.Is(err, tt.want) {
				t.Fatalf("err %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSignRefusesAServerKey(t *testing.T) {
	kp, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sign(kp, "POST", testPath, nil, testNow); err == nil {
		t.Fatal("signed with a server key")
	}
}
