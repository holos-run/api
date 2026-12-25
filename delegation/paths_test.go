// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func openPath(name, path string) PathApproval {
	return PathApproval{Kind: "Workload", Name: name, Path: path, Way: PathWayGitHub, Secret: "hook", Key: "secret", Approver: "user_01ABC"}
}

func TestPathApprovalValidate(t *testing.T) {
	base := PathApproval{Kind: "Workload", Name: "web", Path: "/hooks/a", Approver: "user_01ABC"}
	with := func(f func(*PathApproval)) PathApproval {
		a := base
		f(&a)
		return a
	}
	token := func(issuer string, subjects ...string) PathApproval {
		return with(func(a *PathApproval) { a.Way, a.Issuer, a.Subjects = PathWayToken, issuer, subjects })
	}
	const issuer = "https://token.actions.githubusercontent.com"
	for text, a := range map[string]PathApproval{
		"Workload/web/hooks/a github hook/secret":                                 openPath("web", "/hooks/a"),
		"Workload/web.v2/a/B_~-1.c/ github hook/secret":                           openPath("web.v2", "/a/B_~-1.c/"),
		"Workload/web/hooks/a standard-webhooks hook.v1/a_B.c":                    with(func(a *PathApproval) { a.Way, a.Secret, a.Key = PathWayStandard, "hook.v1", "a_B.c" }),
		"Workload/web/hooks/a cluster-token":                                      with(func(a *PathApproval) { a.Way = PathWayCluster }),
		"Workload/web/hooks/a token " + issuer + " repo:a/b:ref:refs/heads/main x*": token(issuer, "repo:a/b:ref:refs/heads/main", "x*"),
	} {
		if err := a.Validate(); err != nil || a.String() != text {
			t.Errorf("%q: %v, want %q", a, err, text)
		}
		got, err := ParsePathApproval(text)
		a.Approver = ""
		if err != nil || !reflect.DeepEqual(got, a) || !reflect.DeepEqual(PathApprovalFromProto(a.Proto()), a) {
			t.Errorf("ParsePathApproval(%q) = %+v, %v", text, got, err)
		}
	}
	bad := map[string]PathApproval{
		"no kind":             with(func(a *PathApproval) { a.Kind, a.Way = "", PathWayCluster }),
		"a name with a slash": with(func(a *PathApproval) { a.Name, a.Way = "a/b", PathWayCluster }),
		"no way":              base,
		"an unknown way":      with(func(a *PathApproval) { a.Way = "none" }),
		"no secret":           with(func(a *PathApproval) { a.Way = PathWayGitHub }),
		"no key":              with(func(a *PathApproval) { a.Way, a.Secret = PathWayGitHub, "hook" }),
		"a signature with an issuer": with(func(a *PathApproval) {
			a.Way, a.Secret, a.Key, a.Issuer = PathWayGitHub, "hook", "k", issuer
		}),
		"a token with a secret":         with(func(a *PathApproval) { a.Way, a.Issuer, a.Subjects, a.Secret = PathWayToken, issuer, []string{"a"}, "s" }),
		"a cluster token with a secret": with(func(a *PathApproval) { a.Way, a.Secret, a.Key = PathWayCluster, "s", "k" }),
		"a cluster token with subjects": with(func(a *PathApproval) { a.Way, a.Subjects = PathWayCluster, []string{"a"} }),
		"no issuer":                     token("", "a"),
		"an http issuer":                token("http://issuer.example.com", "a"),
		"an issuer with a query":        token(issuer+"?a", "a"),
		"no subject":                    token(issuer),
		"any subject":                   token(issuer, "*"),
		"an empty subject":              token(issuer, ""),
		"a subject with a comma":        token(issuer, "a,b"),
		"a subject with a space":        token(issuer, "a b"),
		"a wildcard in a subject":       token(issuer, "a*b"),
		"a subject twice":               token(issuer, "a", "a"),
		"too many subjects":             token(issuer, strings.Split("a b c d e f g h i j k", " ")...),
		"an approver's e-mail":          with(func(a *PathApproval) { a.Way, a.Approver = PathWayCluster, "ann@example.com" }),
	}
	for _, p := range []string{"", "/", "hooks", "//a", "/a//b", "/./a", "/a/..", "/a/../b", "/.well-known/x", "/a b", "/a,b", "/a%2Fb", "/a?b", "/a#b", "/a\n", "/oauth2", "/oauth2/callback", "/" + strings.Repeat("a", 200)} {
		bad[fmt.Sprintf("the path %q", p)] = with(func(a *PathApproval) { a.Path, a.Way = p, PathWayCluster })
	}
	for name, a := range bad {
		if err := a.Validate(); err == nil {
			t.Errorf("%s: %s is valid", name, a)
		}
	}
	for _, s := range []string{"", "Workload/web/a", "Workload/web cluster-token", "Workload/web/a cluster-token x/y", "Workload/web/a github hook", "Workload/web/a github hook/k x", "Workload/web/a  cluster-token", "Workload/web/a token"} {
		if a, err := ParsePathApproval(s); err == nil {
			t.Errorf("ParsePathApproval(%q) = %+v", s, a)
		}
	}
}

func TestSortPathApprovals(t *testing.T) {
	second := openPath("web", "/a")
	second.Approver = "user_2"
	in := []PathApproval{openPath("web", "/b"), openPath("web", "/a"), second, openPath("api", "/z")}
	want := []PathApproval{in[3], in[1], in[0]}
	if got := SortPathApprovals(in); !reflect.DeepEqual(got, want) || ValidPathApprovals(got) != nil {
		t.Fatalf("SortPathApprovals = %v (%v), want %v", got, ValidPathApprovals(got), want)
	}
}
