// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	testIssuer    = "https://console.holos.build"
	testAudience  = "0f8b6c1e-5b0a-4c55-9d2e-2a3f1c7d9e01"
	testRequestID = "3d6f0a8e-2b1c-4e5f-9a7b-1c2d3e4f5a6b"
)

var testNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func newKey(t *testing.T, kid string, alg jose.SignatureAlgorithm) jose.JSONWebKey {
	t.Helper()
	var key any
	var err error
	switch alg {
	case jose.EdDSA:
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case jose.ES256:
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case jose.RS256, jose.PS256:
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	default:
		t.Fatalf("no generator for %s", alg)
	}
	if err != nil {
		t.Fatal(err)
	}
	return jose.JSONWebKey{Key: key, KeyID: kid, Algorithm: string(alg), Use: "sig"}
}

func keySet(keys ...jose.JSONWebKey) *jose.JSONWebKeySet {
	set := &jose.JSONWebKeySet{}
	for _, k := range keys {
		set.Keys = append(set.Keys, k.Public())
	}
	return set
}

func claimsFor(p Purpose) Claims {
	c := Claims{
		Issuer:        testIssuer,
		Audience:      testAudience,
		Subject:       "user_01HXYZABCDEFGHJKMNPQRSTVWX",
		Email:         "jane@example.com",
		EmailVerified: true,
		Purpose:       p,
		ObjectRef: ObjectRef{
			Project:   "checkout",
			Placement: "dev-east",
			APIGroup:  "contracts.holos.run",
			Kind:      "ProjectContract",
			Name:      "default",
		},
	}
	c.SetRequestID(testRequestID)
	c.SetIssueTime(testNow.Add(-time.Minute))
	switch p {
	case PurposeContractWrite, PurposeContractDelete:
		c.Groups = []string{OwnerGroup("checkout")}
	case PurposeFirstWrite:
		c.Groups = []string{ClaimersGroup}
	case PurposeOwnerChange:
		c.APIGroup, c.Kind, c.Name = "", "", ""
		c.Owners = []string{"jane@example.com", "joe@example.com"}
		c.OwnersGeneration = 7
	case PurposeClaim:
		c.APIGroup, c.Kind, c.Name = "", "", ""
		c.PlacementGeneration = 3
	case PurposeRelease:
		c.APIGroup, c.Kind, c.Name = "", "", ""
		c.PlacementGeneration = 4
	case PurposeFormWrite, PurposeObjectDelete:
		c.APIGroup, c.Kind, c.Name = "api.holos.run", "staticsites", "docs"
		c.Groups = []string{ProjectGroup("checkout", RoleEditor)}
	}
	return c
}

func opts(p Purpose) VerifyOptions {
	return VerifyOptions{Issuer: testIssuer, Audience: testAudience, Purposes: []Purpose{p}, Now: testNow}
}

func TestRoundTrip(t *testing.T) {
	for _, alg := range []jose.SignatureAlgorithm{jose.EdDSA, jose.ES256, jose.RS256, jose.PS256} {
		key := newKey(t, "console-"+strings.ToLower(string(alg)), alg)
		other := newKey(t, "other", jose.EdDSA)
		keys := keySet(other, key)
		for _, p := range Purposes {
			t.Run(string(alg)+"/"+string(p), func(t *testing.T) {
				want := claimsFor(p)
				token, err := Sign(want, key)
				if err != nil {
					t.Fatal(err)
				}
				jws, err := jose.ParseSignedCompact(token, Algorithms)
				if err != nil {
					t.Fatal(err)
				}
				h := jws.Signatures[0].Header
				if h.KeyID != key.KeyID || h.Algorithm != string(alg) || h.ExtraHeaders["typ"] != TokenType {
					t.Fatalf("header kid %q alg %q typ %v", h.KeyID, h.Algorithm, h.ExtraHeaders["typ"])
				}
				got, err := Verify(token, keys, opts(p))
				if err != nil {
					t.Fatal(err)
				}
				if !jsonEqual(t, got, want) {
					t.Fatalf("got %+v, want %+v", got, want)
				}
				if p.namesObject() {
					if err := got.MatchesObject(want.APIGroup, want.Kind, "checkout", want.Name); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(ja) == string(jb)
}

func TestClaimNames(t *testing.T) {
	b, err := json.Marshal(claimsFor(PurposeContractWrite))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		ClaimIssuer, ClaimAudience, ClaimSubject, ClaimEmail, ClaimEmailVerified,
		ClaimGroups, ClaimPurpose, ClaimProject, ClaimPlacement, ClaimAPIGroup,
		ClaimKind, ClaimName, ClaimRequestID, ClaimJWTID, ClaimIssuedAt, ClaimExpiry,
	} {
		if _, ok := m[name]; !ok {
			t.Errorf("claim %q missing from %s", name, b)
		}
	}
	// The object and the purpose are top-level strings, for the
	// authenticator's extra mapping.
	for _, name := range []string{ClaimPurpose, ClaimProject, ClaimPlacement, ClaimAPIGroup, ClaimKind, ClaimName, ClaimRequestID} {
		if _, ok := m[name].(string); !ok {
			t.Errorf("claim %q is not a string", name)
		}
	}
	if len(m) != 16 {
		t.Errorf("%d claims, want 16: %s", len(m), b)
	}
	if m[ClaimExpiry].(float64)-m[ClaimIssuedAt].(float64) != 600 {
		t.Errorf("lifetime is not 600s")
	}

	b, _ = json.Marshal(claimsFor(PurposeOwnerChange))
	m = nil
	_ = json.Unmarshal(b, &m)
	for _, name := range []string{ClaimOwners, ClaimOwnersGeneration} {
		if _, ok := m[name]; !ok {
			t.Errorf("owner change: claim %q missing from %s", name, b)
		}
	}
	// An owner change with no editor or viewer has the bytes it had before
	// the roles, so a broker that does not know them reads it.
	for _, name := range []string{ClaimGroups, ClaimAPIGroup, ClaimKind, ClaimName, ClaimEditors, ClaimViewers, ClaimDisplayName, ClaimDescription, ClaimEnabledCapabilities, ClaimHostApprovals, ClaimLimits, ClaimStops, ClaimStopLifts, ClaimModelShares, ClaimPathApprovals, ClaimAccessApprovals} {
		if _, ok := m[name]; ok {
			t.Errorf("owner change: claim %q present in %s", name, b)
		}
	}
}

func TestBadShapes(t *testing.T) {
	tests := []struct {
		name    string
		purpose Purpose
		mutate  func(*Claims)
	}{
		{"two groups", PurposeContractWrite, func(c *Claims) { c.Groups = append(c.Groups, OwnerGroup("other")) }},
		{"no group", PurposeContractWrite, func(c *Claims) { c.Groups = nil }},
		{"another project's owner group", PurposeContractWrite, func(c *Claims) { c.Groups = []string{OwnerGroup("other")} }},
		{"claimers group on a contract write", PurposeContractWrite, func(c *Claims) { c.Groups = []string{ClaimersGroup} }},
		{"owner group on a first write", PurposeFirstWrite, func(c *Claims) { c.Groups = []string{OwnerGroup("checkout")} }},
		{"owner group on an owner change", PurposeOwnerChange, func(c *Claims) { c.Groups = []string{OwnerGroup("checkout")} }},
		{"claimers group on a delete", PurposeContractDelete, func(c *Claims) { c.Groups = []string{ClaimersGroup} }},
		{"uppercase email", PurposeContractWrite, func(c *Claims) { c.Email = "Jane@example.com" }},
		{"not an email", PurposeContractWrite, func(c *Claims) { c.Email = "jane" }},
		{"unverified email", PurposeContractWrite, func(c *Claims) { c.EmailVerified = false }},
		{"subject not a WorkOS user", PurposeContractWrite, func(c *Claims) { c.Subject = "jane" }},
		{"no issuer", PurposeContractWrite, func(c *Claims) { c.Issuer = "" }},
		{"no audience", PurposeContractWrite, func(c *Claims) { c.Audience = "" }},
		{"unknown purpose", PurposeContractWrite, func(c *Claims) { c.Purpose = "contract-read" }},
		{"lifetime 11 minutes", PurposeContractWrite, func(c *Claims) { c.Expiry += 60 }},
		{"lifetime 9 minutes", PurposeContractWrite, func(c *Claims) { c.Expiry -= 60 }},
		{"jti mismatch", PurposeContractWrite, func(c *Claims) { c.ID = "9d6f0a8e-2b1c-4e5f-9a7b-1c2d3e4f5a6b" }},
		{"request id not a uuid", PurposeContractWrite, func(c *Claims) { c.SetRequestID("req-1") }},
		{"uppercase request id", PurposeContractWrite, func(c *Claims) { c.SetRequestID(strings.ToUpper(testRequestID)) }},
		{"bad project", PurposeContractWrite, func(c *Claims) { c.Project = "Checkout"; c.Groups = []string{OwnerGroup("Checkout")} }},
		{"reserved project", PurposeContractWrite, func(c *Claims) { c.Project = "kube-system"; c.Groups = []string{OwnerGroup("kube-system")} }},
		{"project too short", PurposeContractWrite, func(c *Claims) { c.Project = "c"; c.Groups = []string{OwnerGroup("c")} }},
		{"bad placement", PurposeContractWrite, func(c *Claims) { c.Placement = "project-east" }},
		{"no api group", PurposeContractWrite, func(c *Claims) { c.APIGroup = "" }},
		{"api group without a dot", PurposeContractWrite, func(c *Claims) { c.APIGroup = "apps" }},
		{"lowercase kind", PurposeContractWrite, func(c *Claims) { c.Kind = "projectContract" }},
		{"bad name", PurposeContractWrite, func(c *Claims) { c.Name = "Default_1" }},
		{"owners on a write", PurposeContractWrite, func(c *Claims) { c.Owners = []string{"jane@example.com"} }},
		{"generation on a write", PurposeContractWrite, func(c *Claims) { c.OwnersGeneration = 1 }},
		{"object on an owner change", PurposeOwnerChange, func(c *Claims) { c.Kind = "ProjectContract" }},
		{"generation 0 on an owner change", PurposeOwnerChange, func(c *Claims) { c.OwnersGeneration = 0 }},
		{"unsorted owners", PurposeOwnerChange, func(c *Claims) { c.Owners = []string{"joe@example.com", "jane@example.com"} }},
		{"repeated owner", PurposeOwnerChange, func(c *Claims) { c.Owners = []string{"jane@example.com", "jane@example.com"} }},
		{"uppercase owner", PurposeOwnerChange, func(c *Claims) { c.Owners = []string{"Jane@example.com"} }},
		{"no owners", PurposeOwnerChange, func(c *Claims) { c.Owners = nil }},
		{"no owners but an editor", PurposeOwnerChange, func(c *Claims) { c.Owners, c.Editors = nil, []string{"ed@example.com"} }},
		{"unsorted editors", PurposeOwnerChange, func(c *Claims) { c.Editors = []string{"b@example.com", "a@example.com"} }},
		{"uppercase viewer", PurposeOwnerChange, func(c *Claims) { c.Viewers = []string{"Vi@example.com"} }},
		{"an owner who is an editor too", PurposeOwnerChange, func(c *Claims) { c.Editors = []string{"jane@example.com"} }},
		{"an editor who is a viewer too", PurposeOwnerChange, func(c *Claims) {
			c.Editors, c.Viewers = []string{"ed@example.com"}, []string{"ed@example.com"}
		}},
		{"editor group on a write", PurposeContractWrite, func(c *Claims) { c.Groups = []string{ProjectGroup("checkout", RoleEditor)} }},
		{"viewer group on a delete", PurposeContractDelete, func(c *Claims) { c.Groups = []string{ProjectGroup("checkout", RoleViewer)} }},
		{"editors on a write", PurposeContractWrite, func(c *Claims) { c.Editors = []string{"ed@example.com"} }},
		{"viewers on a first write", PurposeFirstWrite, func(c *Claims) { c.Viewers = []string{"vi@example.com"} }},
		{"a name on a claim", PurposeClaim, func(c *Claims) { c.DisplayName = "Checkout" }},
		{"a description on a write", PurposeContractWrite, func(c *Claims) { c.Description = "Takes payments." }},
		{"a long name", PurposeOwnerChange, func(c *Claims) { c.DisplayName = strings.Repeat("é", 64) }},
		{"a name on two lines", PurposeOwnerChange, func(c *Claims) { c.DisplayName = "Check\nout" }},
		{"a long description", PurposeOwnerChange, func(c *Claims) { c.Description = strings.Repeat("é", 501) }},
		{"a description with an escape", PurposeOwnerChange, func(c *Claims) { c.Description = "\x1b[2J" }},
		{"a capability on a claim", PurposeClaim, func(c *Claims) { c.EnabledCapabilities = []string{"static-sites"} }},
		{"a capability on a write", PurposeContractWrite, func(c *Claims) { c.EnabledCapabilities = []string{"static-sites"} }},
		{"unsorted capabilities", PurposeOwnerChange, func(c *Claims) { c.EnabledCapabilities = []string{"static-sites", "cache"} }},
		{"a repeated capability", PurposeOwnerChange, func(c *Claims) { c.EnabledCapabilities = []string{"cache", "cache"} }},
		{"a capability with a comma", PurposeOwnerChange, func(c *Claims) { c.EnabledCapabilities = []string{"cache,static-sites"} }},
		{"a capability that starts with a digit", PurposeOwnerChange, func(c *Claims) { c.EnabledCapabilities = []string{"3d"} }},
		{"too many capabilities", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxEnabledCapabilities + 1 {
				c.EnabledCapabilities = append(c.EnabledCapabilities, fmt.Sprintf("c%03d", i))
			}
		}},
		{"a host on a claim", PurposeClaim, func(c *Claims) { c.HostApprovals = []HostApproval{approval("Workload", "web", "api.example.com")} }},
		{"a host on a write", PurposeContractWrite, func(c *Claims) { c.HostApprovals = []HostApproval{approval("Workload", "web", "api.example.com")} }},
		{"unsorted hosts", PurposeOwnerChange, func(c *Claims) {
			c.HostApprovals = []HostApproval{approval("Workload", "web", "b.example.com"), approval("Workload", "web", "a.example.com")}
		}},
		{"a host that two owners approved", PurposeOwnerChange, func(c *Claims) {
			other := approval("Workload", "web", "a.example.com")
			other.Approver = "user_2"
			c.HostApprovals = []HostApproval{approval("Workload", "web", "a.example.com"), other}
		}},
		{"too many hosts", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxHostApprovals + 1 {
				c.HostApprovals = append(c.HostApprovals, approval("Workload", "web", fmt.Sprintf("a%03d.example.com", i)))
			}
		}},
		{"hosts that are too long together", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxHostApprovals {
				c.HostApprovals = append(c.HostApprovals, approval("Workload", "web", fmt.Sprintf("a%03d%s.example.com", i, strings.Repeat("."+strings.Repeat("a", 60), 3))))
			}
		}},
		{"a stop on a claim", PurposeClaim, func(c *Claims) { c.Stops = []Stop{aStop("Agent", "a", StopByOwner)} }},
		{"a lift on a write", PurposeContractWrite, func(c *Claims) { c.StopLifts = []StopLift{aLift("Agent", "a", StopByOwner, StopByOwner)} }},
		{"a stop of another project", PurposeOwnerChange, func(c *Claims) { c.Stops = []Stop{aStop(KindProject, "other", StopByOwner)} }},
		{"an opening on a claim", PurposeClaim, func(c *Claims) { c.AccessApprovals = []AccessApproval{letIn("billing", "web")} }},
		{"an opening on a write", PurposeContractWrite, func(c *Claims) { c.AccessApprovals = []AccessApproval{letIn("billing", "web")} }},
		{"unsorted openings", PurposeOwnerChange, func(c *Claims) {
			c.AccessApprovals = []AccessApproval{letIn("billing", "web"), letIn("billing", "api")}
		}},
		{"an opening twice", PurposeOwnerChange, func(c *Claims) {
			c.AccessApprovals = []AccessApproval{letIn("billing", "web"), letIn("billing", "web")}
		}},
		{"an opening for the project itself", PurposeOwnerChange, func(c *Claims) { c.AccessApprovals = []AccessApproval{letIn(c.Project, "web")} }},
		{"too many openings", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxAccessApprovals + 1 {
				c.AccessApprovals = append(c.AccessApprovals, letIn("billing", fmt.Sprintf("web%03d", i)))
			}
		}},
		{"openings of too many bytes", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxAccessApprovals {
				a := letIn("billing", fmt.Sprintf("web%03d", i))
				a.Paths = []string{"/" + strings.Repeat("a", 190)}
				c.AccessApprovals = append(c.AccessApprovals, a)
			}
		}},
		{"a path on a claim", PurposeClaim, func(c *Claims) { c.PathApprovals = []PathApproval{openPath("web", "/a")} }},
		{"a path on a write", PurposeContractWrite, func(c *Claims) { c.PathApprovals = []PathApproval{openPath("web", "/a")} }},
		{"unsorted paths", PurposeOwnerChange, func(c *Claims) {
			c.PathApprovals = []PathApproval{openPath("web", "/b"), openPath("web", "/a")}
		}},
		{"a path twice", PurposeOwnerChange, func(c *Claims) {
			c.PathApprovals = []PathApproval{openPath("web", "/a"), openPath("web", "/a")}
		}},
		{"too many paths", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxPathApprovals + 1 {
				c.PathApprovals = append(c.PathApprovals, openPath("web", fmt.Sprintf("/a%03d", i)))
			}
		}},
		{"paths of too many bytes", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxPathApprovals {
				c.PathApprovals = append(c.PathApprovals, openPath("web", fmt.Sprintf("/a%03d%s", i, strings.Repeat("a", 190))))
			}
		}},
		{"a model share on a claim", PurposeClaim, func(c *Claims) { c.ModelShares = []ModelShare{share("Agent", "a", "1.00")} }},
		{"a model share on a write", PurposeContractWrite, func(c *Claims) { c.ModelShares = []ModelShare{share("Agent", "a", "1.00")} }},
		{"unsorted model shares", PurposeOwnerChange, func(c *Claims) {
			c.ModelShares = []ModelShare{share("Workload", "a", "1.00"), share("Agent", "a", "1.00")}
		}},
		{"two model shares of one app", PurposeOwnerChange, func(c *Claims) {
			c.ModelShares = []ModelShare{share("Agent", "a", "1.00"), share("Agent", "a", "2.00")}
		}},
		{"too many model shares", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxModelShares + 1 {
				c.ModelShares = append(c.ModelShares, share("Agent", fmt.Sprintf("a%03d", i), "1.00"))
			}
		}},
		{"a limit on a claim", PurposeClaim, func(c *Claims) { c.Limits = []LimitRaise{raise("pods", "30")} }},
		{"a limit on a write", PurposeContractWrite, func(c *Claims) { c.Limits = []LimitRaise{raise("pods", "30")} }},
		{"unsorted limits", PurposeOwnerChange, func(c *Claims) { c.Limits = []LimitRaise{raise("requests.cpu", "4"), raise("pods", "30")} }},
		{"a limit that is there twice", PurposeOwnerChange, func(c *Claims) { c.Limits = []LimitRaise{raise("pods", "30"), raise("pods", "40")} }},
		{"a limit in another unit", PurposeOwnerChange, func(c *Claims) { c.Limits = []LimitRaise{raise("requests.memory", "1024Mi")} }},
		{"too many limits", PurposeOwnerChange, func(c *Claims) {
			for i := range MaxLimitRaises + 1 {
				c.Limits = append(c.Limits, raise(fmt.Sprintf("count/k%02d.example.com", i), "3"))
			}
		}},
		{"viewers on a claim", PurposeClaim, func(c *Claims) { c.Viewers = []string{"vi@example.com"} }},
		{"editors on a release", PurposeRelease, func(c *Claims) { c.Editors = []string{"ed@example.com"} }},
		{"no person on a contract write", PurposeContractWrite, func(c *Claims) { c.Subject, c.Email, c.EmailVerified = "", "", false }},
		{"an owner change with an email and no subject", PurposeOwnerChange, func(c *Claims) { c.Subject = "" }},
		{"an owner change with a subject and no email", PurposeOwnerChange, func(c *Claims) { c.Email, c.EmailVerified = "", false }},
		{"an owner change with no person but verified", PurposeOwnerChange, func(c *Claims) { c.Subject, c.Email = "", "" }},
		{"an owner change of a person not verified", PurposeOwnerChange, func(c *Claims) { c.EmailVerified = false }},
		{"placement generation on a write", PurposeContractWrite, func(c *Claims) { c.PlacementGeneration = 1 }},
		{"placement generation on an owner change", PurposeOwnerChange, func(c *Claims) { c.PlacementGeneration = 1 }},
		{"object on a claim", PurposeClaim, func(c *Claims) { c.Kind = "ProjectRoot" }},
		{"group on a claim", PurposeClaim, func(c *Claims) { c.Groups = []string{ClaimersGroup} }},
		{"owners on a claim", PurposeClaim, func(c *Claims) { c.Owners = []string{"jane@example.com"} }},
		{"owners generation on a release", PurposeRelease, func(c *Claims) { c.OwnersGeneration = 1 }},
		{"adopt on a write", PurposeContractWrite, func(c *Claims) { c.Adopt = true }},
		{"adopt on a first write", PurposeFirstWrite, func(c *Claims) { c.Adopt = true }},
		{"adopt on an owner change", PurposeOwnerChange, func(c *Claims) { c.Adopt = true }},
		{"adopt on a release", PurposeRelease, func(c *Claims) { c.Adopt = true }},
		{"generation 0 on a claim", PurposeClaim, func(c *Claims) { c.PlacementGeneration = 0 }},
		{"generation 0 on a release", PurposeRelease, func(c *Claims) { c.PlacementGeneration = 0 }},
		{"no person on a claim", PurposeClaim, func(c *Claims) { c.Subject, c.Email, c.EmailVerified = "", "", false }},
		{"a release with an email and no subject", PurposeRelease, func(c *Claims) { c.Subject = "" }},
		{"no person on a release", PurposeRelease, func(c *Claims) { c.Subject, c.Email, c.EmailVerified = "", "", false }},
		{"bad placement on a release", PurposeRelease, func(c *Claims) { c.Placement = "kube-east" }},
	}
	key := newKey(t, "console-1", jose.EdDSA)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := claimsFor(tt.purpose)
			tt.mutate(&c)
			if err := c.Validate(testNow); !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("Validate: %v, want ErrInvalidRecord", err)
			}
			if _, err := Sign(c, key); !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("Sign: %v, want ErrInvalidRecord", err)
			}
			// A record signed in spite of its shape is refused by Verify.
			token := signRaw(t, c, key, nil)
			_, err := Verify(token, keySet(key), opts(c.Purpose))
			if err == nil {
				t.Fatal("Verify accepted it")
			}
			// An empty iss or aud, or an unknown purpose, is refused as the
			// wrong one before the shape is checked.
			if c.Purpose.Valid() && c.Issuer == testIssuer && c.Audience == testAudience && !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("Verify: %v, want ErrInvalidRecord", err)
			}
		})
	}
}

// signRaw signs any payload, skipping the checks of Sign, the way a forger
// or a buggy signer would.
func signRaw(t *testing.T, payload any, key jose.JSONWebKey, opts *jose.SignerOptions) string {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if opts == nil {
		opts = &jose.SignerOptions{}
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.SignatureAlgorithm(key.Algorithm), Key: &key}, opts.WithType(TokenType))
	if err != nil {
		t.Fatal(err)
	}
	jws, err := signer.Sign(b)
	if err != nil {
		t.Fatal(err)
	}
	s, err := jws.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerifyRefusals(t *testing.T) {
	key := newKey(t, "console-1", jose.EdDSA)
	keys := keySet(key)
	good, err := Sign(claimsFor(PurposeContractWrite), key)
	if err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, token string, keys KeySet, o VerifyOptions, want error, reason delegationv1.Answer_Reason) {
		t.Helper()
		_, err := Verify(token, keys, o)
		if !errors.Is(err, want) {
			t.Fatalf("Verify: %v, want %v", err, want)
		}
		if got := Reason(err); got != reason {
			t.Fatalf("Reason: %v, want %v", got, reason)
		}
	}

	t.Run("wrong audience", func(t *testing.T) {
		o := opts(PurposeContractWrite)
		o.Audience = "another-cluster"
		check(t, good, keys, o, ErrWrongAudience, delegationv1.Answer_REASON_WRONG_AUDIENCE)
	})
	t.Run("wrong issuer", func(t *testing.T) {
		o := opts(PurposeContractWrite)
		o.Issuer = testIssuer + "/"
		check(t, good, keys, o, ErrWrongIssuer, delegationv1.Answer_REASON_WRONG_ISSUER)
	})
	t.Run("expired", func(t *testing.T) {
		o := opts(PurposeContractWrite)
		o.Now = testNow.Add(Lifetime)
		check(t, good, keys, o, ErrExpired, delegationv1.Answer_REASON_RECORD_EXPIRED)
	})
	t.Run("issued in the future", func(t *testing.T) {
		o := opts(PurposeContractWrite)
		o.Now = testNow.Add(-time.Minute - ClockSkew - time.Second)
		check(t, good, keys, o, ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("wrong purpose", func(t *testing.T) {
		check(t, good, keys, opts(PurposeContractDelete), ErrPurposeMismatch, delegationv1.Answer_REASON_PURPOSE_MISMATCH)
		check(t, good, keys, opts(PurposeFirstWrite), ErrPurposeMismatch, delegationv1.Answer_REASON_PURPOSE_MISMATCH)
	})
	t.Run("wrong kid", func(t *testing.T) {
		other := newKey(t, "console-2", jose.EdDSA)
		check(t, good, keySet(other), opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("right kid, other key", func(t *testing.T) {
		other := newKey(t, "console-1", jose.EdDSA)
		check(t, good, keySet(other), opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("key bound to another algorithm", func(t *testing.T) {
		pub := key.Public()
		pub.Algorithm = string(jose.ES256)
		check(t, good, &jose.JSONWebKeySet{Keys: []jose.JSONWebKey{pub}}, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("alg none", func(t *testing.T) {
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"console-1","typ":"JWT"}`))
		parts := strings.Split(good, ".")
		check(t, header+"."+parts[1]+".", keys, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("alg HS256", func(t *testing.T) {
		hmac := jose.JSONWebKey{Key: []byte(strings.Repeat("k", 32)), KeyID: "console-1", Algorithm: string(jose.HS256)}
		token := signRaw(t, claimsFor(PurposeContractWrite), hmac, nil)
		check(t, token, keys, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("no kid", func(t *testing.T) {
		nokid := key
		nokid.KeyID = ""
		token := signRaw(t, claimsFor(PurposeContractWrite), nokid, nil)
		check(t, token, keys, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("tampered payload", func(t *testing.T) {
		c := claimsFor(PurposeContractWrite)
		c.Name = "other"
		b, _ := json.Marshal(c)
		parts := strings.Split(good, ".")
		token := parts[0] + "." + base64.RawURLEncoding.EncodeToString(b) + "." + parts[2]
		check(t, token, keys, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("unknown claim", func(t *testing.T) {
		b, _ := json.Marshal(claimsFor(PurposeContractWrite))
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		m["holos_role"] = "admin"
		check(t, signRaw(t, m, key, nil), keys, opts(PurposeContractWrite), ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("audience as a list", func(t *testing.T) {
		b, _ := json.Marshal(claimsFor(PurposeContractWrite))
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		m["aud"] = []string{testAudience}
		check(t, signRaw(t, m, key, nil), keys, opts(PurposeContractWrite), ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("claim name in another case", func(t *testing.T) {
		payload := strings.Replace(string(mustJSON(t, claimsFor(PurposeContractWrite))), `}`, `,"HOLOS_NAME":"other"}`, 1)
		check(t, signRaw(t, json.RawMessage(payload), key, nil), keys, opts(PurposeContractWrite), ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("repeated claim", func(t *testing.T) {
		payload := strings.Replace(string(mustJSON(t, claimsFor(PurposeContractWrite))), `}`, `,"holos_name":"other"}`, 1)
		check(t, signRaw(t, json.RawMessage(payload), key, nil), keys, opts(PurposeContractWrite), ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("payload not an object", func(t *testing.T) {
		check(t, signRaw(t, json.RawMessage(`["iss"]`), key, nil), keys, opts(PurposeContractWrite), ErrInvalidRecord, delegationv1.Answer_REASON_INVALID_RECORD)
	})
	t.Run("encryption key", func(t *testing.T) {
		pub := key.Public()
		pub.Use = "enc"
		check(t, good, &jose.JSONWebKeySet{Keys: []jose.JSONWebKey{pub}}, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
	t.Run("JSON serialization", func(t *testing.T) {
		jws, err := jose.ParseSignedCompact(good, Algorithms)
		if err != nil {
			t.Fatal(err)
		}
		check(t, jws.FullSerialize(), keys, opts(PurposeContractWrite), ErrBadSignature, delegationv1.Answer_REASON_BAD_SIGNATURE)
	})
}

func TestSignRefusesKeys(t *testing.T) {
	c := claimsFor(PurposeContractWrite)
	key := newKey(t, "console-1", jose.EdDSA)

	nokid := key
	nokid.KeyID = ""
	if _, err := Sign(c, nokid); err == nil {
		t.Error("signed with a key without a kid")
	}
	if _, err := Sign(c, key.Public()); err == nil {
		t.Error("signed with a public key")
	}
	hmac := jose.JSONWebKey{Key: []byte(strings.Repeat("k", 32)), KeyID: "h", Algorithm: string(jose.HS256)}
	if _, err := Sign(c, hmac); err == nil {
		t.Error("signed with HS256")
	}
	noalg := key
	noalg.Algorithm = ""
	if _, err := Sign(c, noalg); err == nil {
		t.Error("signed with a key without an algorithm")
	}
}

func TestGroups(t *testing.T) {
	if got := OwnerGroup("checkout"); got != "/projects/checkout/roles/owner" {
		t.Fatalf("OwnerGroup: %q", got)
	}
	if p, r, ok := ParseProjectGroup("/projects/checkout/roles/owner"); !ok || p != "checkout" || r != RoleOwner {
		t.Fatalf("ParseProjectGroup: %q %q %v", p, r, ok)
	}
	for _, g := range []string{ClaimersGroup, "/projects/checkout/roles/admin", "/projects/kube-system/roles/owner", "projects/checkout/roles/owner", "/projects/checkout/roles/owner/x"} {
		if _, _, ok := ParseProjectGroup(g); ok {
			t.Errorf("ParseProjectGroup(%q) parsed", g)
		}
	}
}

func TestKeys(t *testing.T) {
	o := ObjectRef{Project: "checkout", Placement: "dev-east", APIGroup: "contracts.holos.run", Kind: "ProjectContract", Name: "web.v1"}
	key, err := EnvelopeKey(o)
	if err != nil {
		t.Fatal(err)
	}
	if want := "holos.console.delegations.checkout.contracts_holos_run.ProjectContract.web_v1"; key != want {
		t.Fatalf("EnvelopeKey: %q, want %q", key, want)
	}
	back, err := ParseEnvelopeKey(key)
	if err != nil {
		t.Fatal(err)
	}
	want := o
	want.Placement = ""
	if back != want {
		t.Fatalf("ParseEnvelopeKey: %+v, want %+v", back, want)
	}
	for _, bad := range []string{
		"holos.console.delegations.checkout.contracts_holos_run.ProjectContract",
		"holos.console.agents.checkout.contracts_holos_run.ProjectContract.web",
		"holos.console.delegations.Checkout.contracts_holos_run.ProjectContract.web",
		"holos.console.delegations.checkout.contracts_holos_run.ProjectContract.web.v1",
	} {
		if _, err := ParseEnvelopeKey(bad); err == nil {
			t.Errorf("ParseEnvelopeKey(%q) parsed", bad)
		}
	}
	if _, err := EnvelopeKey(ObjectRef{Project: "checkout", Placement: "dev-east"}); err == nil {
		t.Error("EnvelopeKey of an empty object")
	}

	owners, err := OwnersKey("checkout")
	if err != nil || owners != "holos.console.owners.checkout" {
		t.Fatalf("OwnersKey: %q %v", owners, err)
	}
	if k, err := claimsFor(PurposeOwnerChange).Key(); err != nil || k != owners {
		t.Fatalf("owner change Key: %q %v", k, err)
	}
	if k, err := claimsFor(PurposeContractDelete).Key(); err != nil || k != "holos.console.delegations.checkout.contracts_holos_run.ProjectContract.default" {
		t.Fatalf("delete Key: %q %v", k, err)
	}
	placement, err := PlacementKey("checkout")
	if err != nil || placement != "holos.console.placements.checkout" {
		t.Fatalf("PlacementKey: %q %v", placement, err)
	}
	if _, err := PlacementKey("kube-system"); err == nil {
		t.Error("PlacementKey of a reserved project")
	}
	for _, p := range []Purpose{PurposeClaim, PurposeRelease} {
		if k, err := claimsFor(p).Key(); err != nil || k != placement {
			t.Fatalf("%s Key: %q %v", p, k, err)
		}
	}
	if PlacementReportSubject != "holos.console.broker.placement" || ClaimPolicySubject != "holos.console.broker.claimpolicy" ||
		CapabilityUsageSubject != "holos.console.broker.usage" {
		t.Fatalf("subjects: %q %q", PlacementReportSubject, ClaimPolicySubject)
	}
	if EmergencyUpdateKey != "holos.console.broker.update" {
		t.Fatalf("EmergencyUpdateKey: %q", EmergencyUpdateKey)
	}
	if MinHold <= Lifetime+ClockSkew || Tombstone != Lifetime+ClockSkew {
		t.Fatalf("MinHold %s, Tombstone %s", MinHold, Tombstone)
	}
	if AnswerSubject != "holos.console.delegation.answer" {
		t.Fatalf("AnswerSubject: %q", AnswerSubject)
	}
}

func TestMatchesInstance(t *testing.T) {
	c := claimsFor(PurposeContractWrite)
	instance, err := structpb.NewStruct(map[string]any{
		"apiVersion": "contracts.holos.run/v1alpha1",
		"kind":       "ProjectContract",
		"metadata":   map[string]any{"name": "default", "namespace": "checkout"},
		"spec":       map[string]any{"replicas": 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.MatchesInstance(instance.AsMap()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(m map[string]any){
		"group":     func(m map[string]any) { m["apiVersion"] = "other.holos.run/v1alpha1" },
		"core":      func(m map[string]any) { m["apiVersion"] = "v1" },
		"kind":      func(m map[string]any) { m["kind"] = "Secret" },
		"name":      func(m map[string]any) { m["metadata"].(map[string]any)["name"] = "other" },
		"namespace": func(m map[string]any) { m["metadata"].(map[string]any)["namespace"] = "other" },
		"no ns":     func(m map[string]any) { delete(m["metadata"].(map[string]any), "namespace") },
	} {
		m := instance.AsMap()
		mutate(m)
		if err := c.MatchesInstance(m); !errors.Is(err, ErrObjectMismatch) || Reason(err) != delegationv1.Answer_REASON_OBJECT_MISMATCH {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := claimsFor(PurposeOwnerChange).MatchesInstance(instance.AsMap()); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("owner change matched an instance: %v", err)
	}
}

func TestProto(t *testing.T) {
	for _, p := range Purposes {
		c := claimsFor(p)
		m := c.Proto()
		if m.GetPurpose() == delegationv1.Purpose_PURPOSE_UNSPECIFIED {
			t.Fatalf("%s: unspecified purpose", p)
		}
		back, err := ClaimsFromProto(m)
		if err != nil {
			t.Fatal(err)
		}
		if !jsonEqual(t, back, c) {
			t.Fatalf("%s: got %+v, want %+v", p, back, c)
		}
		if !proto.Equal(back.Proto(), m) {
			t.Fatalf("%s: proto round trip differs", p)
		}
	}
	if _, err := ClaimsFromProto(&delegationv1.Claims{}); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("ClaimsFromProto of an empty message: %v", err)
	}
	if RoleOwner.Proto() != delegationv1.Role_ROLE_OWNER {
		t.Fatal("RoleOwner.Proto")
	}
}

// TestValidDescriptionUTF8 checks that a text that is not UTF-8 is refused
// before it is signed: JSON would replace its bytes.
func TestValidDescriptionUTF8(t *testing.T) {
	c := claimsFor(PurposeOwnerChange)
	c.Description = "\xff"
	if err := c.ValidateShape(); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("ValidateShape = %v", err)
	}
}

// TestMembersRoundTrip checks that an owner change with editors and viewers
// signs, verifies and survives the proto, and that a person in two lists
// keeps the highest role.
func TestMembersRoundTrip(t *testing.T) {
	m := SortMembers(Members{
		Owners:  []string{"Joe@example.com", "jane@example.com"},
		Editors: []string{"ed@example.com", "JANE@example.com"},
		Viewers: []string{"vi@example.com", "Ed@example.com", "joe@example.com"},
	})
	want := Members{Owners: []string{"jane@example.com", "joe@example.com"}, Editors: []string{"ed@example.com"}, Viewers: []string{"vi@example.com"}}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("SortMembers = %+v, want %+v", m, want)
	}
	c := claimsFor(PurposeOwnerChange)
	c.Owners, c.Editors, c.Viewers = m.Owners, m.Editors, m.Viewers
	c.DisplayName, c.Description = strings.Repeat("é", 63), "Takes payments.\n\t<b>& refunds</b>"+strings.Repeat("é", 400)
	c.EnabledCapabilities = []string{"cache", "static-sites"}
	c.HostApprovals = []HostApproval{approval("EgressPolicy", "payments", "api.example.com"), approval(KindPod, "Web_1", "api.example.com")}
	c.Limits = []LimitRaise{raise("count/clusters.postgresql.cnpg.io", "5"), raise("limits.memory", "12Gi")}
	c.Stops = []Stop{aStop("Agent", "a", StopByOwner), aStop(KindProject, c.Project, StopByPlatformTeam)}
	c.StopLifts = []StopLift{aLift("Agent", "a", StopByPlatformTeam, StopByPlatformTeam)}
	c.ModelShares = []ModelShare{share("Agent", "helper", "2.50"), share("Workload", "web", "40000.00")}
	c.PathApprovals = []PathApproval{openPath("web", "/hooks/github"), {
		Kind: "Workload", Name: "web", Path: "/run", Way: PathWayToken, Issuer: "https://issuer.example.com",
		Subjects: []string{"repo:acme/web:*", "ann"}, Approver: "user_01ABC",
	}}
	c.AccessApprovals = []AccessApproval{{Addresses: "203.0.113.0/24", Approver: "user_01ABC"}, letIn("billing", "web")}
	key := newKey(t, "k1", jose.EdDSA)
	set := keySet(key)
	rec, err := Sign(c, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(rec, set, opts(PurposeOwnerChange))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Members(), want) {
		t.Fatalf("verified members = %+v", got.Members())
	}
	back, err := ClaimsFromProto(got.Proto())
	if err != nil || !reflect.DeepEqual(back, got) {
		t.Fatalf("proto round trip = %+v, %v", back, err)
	}
}

func TestSortOwners(t *testing.T) {
	got := SortOwners([]string{"Joe@example.com", "jane@example.com", "joe@example.com"})
	if strings.Join(got, ",") != "jane@example.com,joe@example.com" {
		t.Fatalf("SortOwners: %q", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVerifyPurposes(t *testing.T) {
	key := newKey(t, "console-1", jose.EdDSA)
	keys := keySet(key)
	objectKey := VerifyOptions{Issuer: testIssuer, Audience: testAudience, Now: testNow,
		Purposes: []Purpose{PurposeContractWrite, PurposeFirstWrite, PurposeContractDelete}}
	for _, p := range Purposes {
		token, err := Sign(claimsFor(p), key)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Verify(token, keys, objectKey)
		if !slices.Contains(objectKey.Purposes, p) {
			if !errors.Is(err, ErrPurposeMismatch) {
				t.Errorf("%s at an object key: %v", p, err)
			}
		} else if err != nil {
			t.Errorf("%s at an object key: %v", p, err)
		}
	}
	token, _ := Sign(claimsFor(PurposeContractWrite), key)
	empty := opts(PurposeContractWrite)
	empty.Purposes = nil
	if _, err := Verify(token, keys, empty); err == nil {
		t.Error("Verify with no purposes")
	}
	unknown := opts(PurposeContractWrite)
	unknown.Purposes = []Purpose{"contract-read"}
	if _, err := Verify(token, keys, unknown); err == nil {
		t.Error("Verify with an unknown purpose")
	}
	if _, err := Verify(token, nil, opts(PurposeContractWrite)); err == nil {
		t.Error("Verify with a nil key set")
	}
}

func TestCheckEnvelope(t *testing.T) {
	instance := map[string]any{
		"apiVersion": "contracts.holos.run/v1alpha1",
		"kind":       "ProjectContract",
		"metadata":   map[string]any{"name": "default", "namespace": "checkout"},
	}
	for _, tt := range []struct {
		purpose  Purpose
		instance map[string]any
		want     error
	}{
		{PurposeContractWrite, instance, nil},
		{PurposeFirstWrite, instance, nil},
		{PurposeContractDelete, nil, nil},
		{PurposeContractDelete, map[string]any{}, nil},
		{PurposeOwnerChange, nil, nil},
		{PurposeContractWrite, nil, ErrPurposeMismatch},
		{PurposeFirstWrite, map[string]any{}, ErrPurposeMismatch},
		{PurposeContractDelete, instance, ErrPurposeMismatch},
		{PurposeOwnerChange, instance, ErrPurposeMismatch},
		{PurposeContractWrite, map[string]any{"kind": "Secret"}, ErrObjectMismatch},
		{PurposeClaim, nil, ErrPurposeMismatch},
		{PurposeRelease, nil, ErrPurposeMismatch},
	} {
		err := CheckEnvelope(claimsFor(tt.purpose), tt.instance)
		if (tt.want == nil && err != nil) || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s with %d fields: %v, want %v", tt.purpose, len(tt.instance), err, tt.want)
		}
	}
}

func TestSignRefusesEncryptionKey(t *testing.T) {
	key := newKey(t, "console-1", jose.EdDSA)
	key.Use = "enc"
	if _, err := Sign(claimsFor(PurposeContractWrite), key); err == nil {
		t.Error("signed with an encryption key")
	}
}

func TestProtoEdges(t *testing.T) {
	if r, err := RoleFromProto(delegationv1.Role_ROLE_OWNER); err != nil || r != RoleOwner {
		t.Errorf("RoleFromProto: %q %v", r, err)
	}
	if _, err := RoleFromProto(delegationv1.Role_ROLE_UNSPECIFIED); err == nil {
		t.Error("RoleFromProto of ROLE_UNSPECIFIED")
	}
	m := Claims{}.Proto()
	if m.GetIssueTime() != nil || m.GetExpireTime() != nil {
		t.Error("zero times are not nil")
	}
}

// TestOwnerChangeWithNoPerson checks that an owner change may name no
// person, as a removal has nobody behind it, and still round-trips.
func TestOwnerChangeWithNoPerson(t *testing.T) {
	key := newKey(t, "console", jose.EdDSA)
	want := claimsFor(PurposeOwnerChange)
	want.Subject, want.Email, want.EmailVerified = "", "", false
	token, err := Sign(want, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(token, keySet(key), opts(PurposeOwnerChange))
	if err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// TestCheckOwnerChange checks the broker's rule for an owner change: a
// higher generation applies, the same change again does nothing, and an
// older one, or one of the same generation with other owners, is stale.
func TestCheckOwnerChange(t *testing.T) {
	c := claimsFor(PurposeOwnerChange) // generation 7, jane and joe
	c.Editors, c.Viewers = []string{"ed@example.com"}, []string{"vi@example.com"}
	for _, tt := range []struct {
		name       string
		generation int64
		held       Members
		apply      bool
		stale      bool
	}{
		{"a broker that holds none", 0, Members{}, true, false},
		{"a higher generation", 6, Members{Owners: []string{"jane@example.com"}}, true, false},
		{"the same change again", 7, Members{Owners: []string{"Joe@example.com", "jane@example.com"}, Editors: []string{"ed@example.com"}, Viewers: []string{"vi@example.com"}}, false, false},
		{"the same generation with other owners", 7, Members{Owners: []string{"jane@example.com"}, Editors: []string{"ed@example.com"}, Viewers: []string{"vi@example.com"}}, false, true},
		{"the same generation with the owners alone", 7, Members{Owners: []string{"jane@example.com", "joe@example.com"}}, false, true},
		{"the same generation with the roles swapped", 7, Members{Owners: []string{"jane@example.com", "joe@example.com"}, Editors: []string{"vi@example.com"}, Viewers: []string{"ed@example.com"}}, false, true},
		{"an older change", 8, Members{Owners: []string{"jane@example.com"}}, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			apply, err := c.CheckOwnerChange(tt.generation, tt.held)
			if apply != tt.apply || errors.Is(err, ErrCounterStale) != tt.stale || (err != nil) != tt.stale {
				t.Fatalf("apply %v, err %v; want apply %v, stale %v", apply, err, tt.apply, tt.stale)
			}
			if tt.stale && Reason(err) != delegationv1.Answer_REASON_COUNTER_STALE {
				t.Fatalf("reason %v, want COUNTER_STALE", Reason(err))
			}
		})
	}
	if _, err := claimsFor(PurposeContractWrite).CheckOwnerChange(0, Members{}); !errors.Is(err, ErrPurposeMismatch) {
		t.Fatalf("a contract write as an owner change: %v", err)
	}
}

// TestPlacementRoundTrip checks that a claim and a release verify at the
// placements key, where the broker accepts both, and that neither matches
// an object.
func TestPlacementRoundTrip(t *testing.T) {
	key := newKey(t, "console", jose.EdDSA)
	placementKey := VerifyOptions{
		Issuer: testIssuer, Audience: testAudience, Now: testNow,
		Purposes: []Purpose{PurposeClaim, PurposeRelease},
	}
	for _, p := range []Purpose{PurposeClaim, PurposeRelease} {
		want := claimsFor(p)
		token, err := Sign(want, key)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Verify(token, keySet(key), placementKey)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if !jsonEqual(t, got, want) {
			t.Fatalf("%s: got %+v, want %+v", p, got, want)
		}
		if got.PlacementGeneration != want.PlacementGeneration {
			t.Fatalf("%s: placement generation %d, want %d", p, got.PlacementGeneration, want.PlacementGeneration)
		}
		if err := got.MatchesObject("contracts.holos.run", "ProjectContract", "checkout", "default"); !errors.Is(err, ErrObjectMismatch) {
			t.Fatalf("%s matched an object: %v", p, err)
		}
	}
	for _, p := range []Purpose{PurposeOwnerChange, PurposeFirstWrite} {
		token, err := Sign(claimsFor(p), key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Verify(token, keySet(key), placementKey); !errors.Is(err, ErrPurposeMismatch) {
			t.Fatalf("%s at the placements key: %v", p, err)
		}
	}
}

// TestAdoptRoundTrip checks that a claim that may adopt a namespace keeps
// the mark through a record and the proto message, that one that may not
// holds no such claim, and what the adoption marker says.
func TestAdoptRoundTrip(t *testing.T) {
	key := newKey(t, "console", jose.EdDSA)
	for _, adopt := range []bool{true, false} {
		want := claimsFor(PurposeClaim)
		want.Adopt = adopt
		token, err := Sign(want, key)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Verify(token, keySet(key), opts(PurposeClaim))
		if err != nil {
			t.Fatal(err)
		}
		if got.Adopt != adopt {
			t.Fatalf("adopt %v, want %v", got.Adopt, adopt)
		}
		back, err := ClaimsFromProto(got.Proto())
		if err != nil || back.Adopt != adopt {
			t.Fatalf("adopt %v through the proto, %v, want %v", back.Adopt, err, adopt)
		}
		b, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), ClaimAdopt) != adopt {
			t.Fatalf("the payload %s, want %s only when it adopts", b, ClaimAdopt)
		}
	}
	const cmd = "kubectl create configmap holos-project-adoption -n checkout --from-literal=placement=projects/checkout/placements/dev-east"
	if got := AdoptionCommand("checkout", "dev-east"); got != cmd {
		t.Fatalf("command %q, want %q", got, cmd)
	}
}

// TestCheckPlacementChange checks the broker's rule for a claim or a
// release: a higher generation applies, the same record again does
// nothing, and an older one, or one of the same generation with the other
// purpose, is stale.
func TestCheckPlacementChange(t *testing.T) {
	claim := claimsFor(PurposeClaim)     // generation 3
	release := claimsFor(PurposeRelease) // generation 4
	for _, tt := range []struct {
		name        string
		c           Claims
		generation  int64
		heldPurpose Purpose
		apply       bool
		stale       bool
	}{
		{"a first claim", claim, 0, "", true, false},
		{"a claim after a release", claim, 2, PurposeRelease, true, false},
		{"the same claim again", claim, 3, PurposeClaim, false, false},
		{"a release of the held claim", release, 3, PurposeClaim, true, false},
		{"the same release again", release, 4, PurposeRelease, false, false},
		{"a replayed claim after its release", claim, 4, PurposeRelease, false, true},
		{"a replayed release after a claim again", release, 5, PurposeClaim, false, true},
		{"a claim of the release's generation", claim, 3, PurposeRelease, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			apply, err := tt.c.CheckPlacementChange(tt.generation, tt.heldPurpose)
			if apply != tt.apply || errors.Is(err, ErrCounterStale) != tt.stale || (err != nil) != tt.stale {
				t.Fatalf("apply %v, err %v; want apply %v, stale %v", apply, err, tt.apply, tt.stale)
			}
			if tt.stale && Reason(err) != delegationv1.Answer_REASON_COUNTER_STALE {
				t.Fatalf("reason %v, want COUNTER_STALE", Reason(err))
			}
		})
	}
	if _, err := claimsFor(PurposeOwnerChange).CheckPlacementChange(0, ""); !errors.Is(err, ErrPurposeMismatch) {
		t.Fatalf("an owner change as a placement change: %v", err)
	}
	for _, tt := range []struct {
		name        string
		generation  int64
		heldPurpose Purpose
	}{
		{"a held generation with no purpose", 3, ""},
		{"a held generation of an owner change", 3, PurposeOwnerChange},
		{"a purpose with no held generation", 0, PurposeClaim},
		{"a negative held generation", -1, ""},
	} {
		apply, err := claim.CheckPlacementChange(tt.generation, tt.heldPurpose)
		if apply || err == nil || errors.Is(err, ErrCounterStale) {
			t.Errorf("%s: apply %v, err %v; want an error that is not stale", tt.name, apply, err)
		}
	}
}

// TestCheckClaim checks that a claim's first write must be a first write
// for the same project, placement and person.
func TestCheckClaim(t *testing.T) {
	claim := claimsFor(PurposeClaim)
	fw := claimsFor(PurposeFirstWrite)
	const group, kind = "contracts.holos.run", "ProjectContract"
	if err := claim.CheckClaim(fw, group, kind); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		claim  Claims
		mutate func(*Claims)
		want   error
	}{
		{"a contract write as the first write", claim, func(c *Claims) { *c = claimsFor(PurposeContractWrite) }, ErrPurposeMismatch},
		{"another project", claim, func(c *Claims) { c.Project = "billing" }, ErrObjectMismatch},
		{"another placement", claim, func(c *Claims) { c.Placement = "dev-west" }, ErrObjectMismatch},
		{"another person", claim, func(c *Claims) { c.Email = "joe@example.com" }, ErrObjectMismatch},
		{"another audience", claim, func(c *Claims) { c.Audience = "other-cluster" }, ErrObjectMismatch},
		{"another issuer", claim, func(c *Claims) { c.Issuer = "https://other.example.com" }, ErrObjectMismatch},
		{"another kind than the root", claim, func(c *Claims) { c.Kind = "ConfigMap" }, ErrObjectMismatch},
		{"another group than the root", claim, func(c *Claims) { c.APIGroup = "other.holos.run" }, ErrObjectMismatch},
		{"a release as the claim", claimsFor(PurposeRelease), func(*Claims) {}, ErrPurposeMismatch},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := fw
			tt.mutate(&f)
			if err := tt.claim.CheckClaim(f, group, kind); !errors.Is(err, tt.want) {
				t.Fatalf("err %v, want %v", err, tt.want)
			}
		})
	}
	if err := claim.CheckClaim(fw, "", ""); err == nil {
		t.Fatal("CheckClaim with no root kind")
	}
}

func TestFormWrite(t *testing.T) {
	owner := claimsFor(PurposeFormWrite)
	owner.Groups = []string{OwnerGroup("checkout")}
	if err := owner.ValidateShape(); err != nil {
		t.Errorf("an owner: %v", err)
	}
	for name, change := range map[string]func(*Claims){
		"a viewer":                    func(c *Claims) { c.Groups = []string{ProjectGroup("checkout", RoleViewer)} },
		"an editor of another":        func(c *Claims) { c.Groups = []string{ProjectGroup("billing", RoleEditor)} },
		"the claimers":                func(c *Claims) { c.Groups = []string{ClaimersGroup} },
		"both roles":                  func(c *Claims) { c.Groups = append(c.Groups, OwnerGroup("checkout")) },
		"no group":                    func(c *Claims) { c.Groups = nil },
		"a kind":                      func(c *Claims) { c.Kind = "StaticSite" },
		"a subresource":               func(c *Claims) { c.Kind = "staticsites/status" },
		"no object":                   func(c *Claims) { c.APIGroup, c.Kind, c.Name = "", "", "" },
		"a core kind":                 func(c *Claims) { c.APIGroup = "" },
		"owners":                      func(c *Claims) { c.Owners = []string{"a@example.com"} },
		"an editor's contract write":  func(c *Claims) { c.Purpose, c.Kind = PurposeContractWrite, "StaticSite" },
		"an editor's contract delete": func(c *Claims) { c.Purpose, c.Kind = PurposeContractDelete, "StaticSite" },
	} {
		c := claimsFor(PurposeFormWrite)
		change(&c)
		if err := c.ValidateShape(); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c := claimsFor(PurposeFormWrite)
	if _, err := c.Key(); !errors.Is(err, ErrPurposeMismatch) {
		t.Errorf("Key: %v", err)
	}
	if err := CheckEnvelope(c, nil); !errors.Is(err, ErrPurposeMismatch) {
		t.Errorf("CheckEnvelope: %v", err)
	}
}

func TestObjectDelete(t *testing.T) {
	c := claimsFor(PurposeObjectDelete)
	for _, g := range []string{OwnerGroup("checkout"), ProjectGroup("checkout", RoleEditor)} {
		c.Groups = []string{g}
		if err := c.ValidateShape(); err != nil {
			t.Errorf("%s: %v", g, err)
		}
	}
	for name, change := range map[string]func(*Claims){
		"a viewer":             func(c *Claims) { c.Groups = []string{ProjectGroup("checkout", RoleViewer)} },
		"an editor of another": func(c *Claims) { c.Groups = []string{ProjectGroup("billing", RoleEditor)} },
		"a kind":               func(c *Claims) { c.Kind = "StaticSite" },
		"a subresource":        func(c *Claims) { c.Kind = "staticsites/status" },
		"no object":            func(c *Claims) { c.Name = "" },
		"every object":         func(c *Claims) { c.Name = "*" },
	} {
		c := claimsFor(PurposeObjectDelete)
		change(&c)
		if err := c.ValidateShape(); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: %v", name, err)
		}
	}
	key, err := c.Key()
	// The key is in the console and in the broker, so it never changes.
	if want := "holos.console.forms.checkout.0c605de6bf95afc01aea91bafe248397"; err != nil || key != want {
		t.Errorf("Key: %s, %v, want %s", key, err, want)
	}
	if err := CheckEnvelope(c, nil); !errors.Is(err, ErrPurposeMismatch) {
		t.Errorf("CheckEnvelope: %v", err)
	}
	// Neither takes the other's place.
	if form, err := FormChangeKey(c.ObjectRef, &consolev1.FormChange{}); err != nil || form == key {
		t.Errorf("the key of a form change is %s, %v", form, err)
	}
	// A record of one purpose is not one of the other.
	k := newKey(t, "console", jose.EdDSA)
	for _, p := range []Purpose{PurposeFormWrite, PurposeObjectDelete} {
		token, err := Sign(claimsFor(p), k)
		if err != nil {
			t.Fatal(err)
		}
		other := PurposeFormWrite
		if p == other {
			other = PurposeObjectDelete
		}
		if _, err := Verify(token, keySet(k), opts(other)); !errors.Is(err, ErrPurposeMismatch) {
			t.Errorf("a %s record as a %s record: %v", p, other, err)
		}
	}
}

func TestFormChangeKey(t *testing.T) {
	o := claimsFor(PurposeFormWrite).ObjectRef
	add := func(email string) *consolev1.FormChange {
		return &consolev1.FormChange{CapabilityId: "static-sites", FormId: "share", EntryChange: &consolev1.FormChange_AddEntry{AddEntry: &consolev1.FormChange_Entry{Path: "spec.viewers", Email: email}}}
	}
	key := func(o ObjectRef, c *consolev1.FormChange) string {
		k, err := FormChangeKey(o, c)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	ann := key(o, add("ann@example.com"))
	// The key is in the console and in the broker, so it never changes.
	if want := "holos.console.forms.checkout.e823085fe56abc701664d61f1393fb3b"; ann != want {
		t.Errorf("key %s, want %s", ann, want)
	}
	remove := add("ann@example.com")
	remove.EntryChange = &consolev1.FormChange_RemoveEntry{RemoveEntry: &consolev1.FormChange_Entry{Path: "spec.viewers", Email: "ann@example.com"}}
	if key(o, remove) != ann {
		t.Error("the add and the remove of one entry have two keys")
	}
	remove.CapabilityId, remove.FormId = "other", "unshare"
	if key(o, remove) != ann {
		t.Error("the change of one entry has a key for each form")
	}
	other := o
	other.Name = "docs2"
	whole := &consolev1.FormChange{CapabilityId: "static-sites", FormId: "share"}
	seen := map[string]bool{ann: true}
	for _, k := range []string{key(o, add("bob@example.com")), key(other, add("ann@example.com")), key(o, whole)} {
		if seen[k] {
			t.Errorf("%s is the key of two things", k)
		}
		seen[k] = true
	}
	o.Kind = "StaticSite"
	if _, err := FormChangeKey(o, whole); err == nil {
		t.Error("accepted a kind")
	}
}
