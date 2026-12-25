// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"reflect"
	"strings"
	"testing"
)

func letIn(project, service string) AccessApproval {
	return AccessApproval{Project: project, ServiceAccount: "invoices", Service: service, Methods: []string{"GET"}, Paths: []string{"/api"}, Time: 1_800_000_000, Approver: "user_01ABC"}
}

func TestAccessApprovalValidate(t *testing.T) {
	with := func(f func(*AccessApproval)) AccessApproval {
		a := letIn("billing", "web")
		f(&a)
		return a
	}
	addresses := func(v string) AccessApproval { return AccessApproval{Addresses: v, Approver: "user_01ABC"} }
	for text, a := range map[string]AccessApproval{
		"App/billing/invoices/web 1800000000 GET /api": letIn("billing", "web"),
		"App/billing/a.b/web 1800000000 *": with(func(a *AccessApproval) {
			a.ServiceAccount, a.Methods, a.Paths = "a.b", nil, nil
		}),
		"App/billing/invoices/web 1800000000 GET+POST /api /api/* /v1/x:run": with(func(a *AccessApproval) {
			a.Methods, a.Paths = []string{"GET", "POST"}, []string{"/api", "/api/*", "/v1/x:run"}
		}),
		"App/billing/invoices/web 1800000000 * / /.well-known/a": with(func(a *AccessApproval) {
			a.Methods, a.Paths = nil, []string{"/", "/.well-known/a"}
		}),
		"Addresses/203.0.113.0/24":  addresses("203.0.113.0/24"),
		"Addresses/203.0.113.7/32":  addresses("203.0.113.7/32"),
		"Addresses/2001:db8:1::/48": addresses("2001:db8:1::/48"),
	} {
		if err := a.Validate(); err != nil || a.String() != text {
			t.Errorf("%q: %v, want %q", a, err, text)
		}
		got, err := ParseAccessApproval(text)
		a.Approver = ""
		if err != nil || !reflect.DeepEqual(got, a) || !reflect.DeepEqual(AccessApprovalFromProto(a.Proto()), a) {
			t.Errorf("ParseAccessApproval(%q) = %+v, %v", text, got, err)
		}
	}
	bad := map[string]AccessApproval{
		"nothing":                     {Approver: "user_01ABC"},
		"no project":                  with(func(a *AccessApproval) { a.Project = "" }),
		"any project":                 with(func(a *AccessApproval) { a.Project = "*" }),
		"no service account":          with(func(a *AccessApproval) { a.ServiceAccount = "" }),
		"the default service account": with(func(a *AccessApproval) { a.ServiceAccount = "default" }),
		"any service account":         with(func(a *AccessApproval) { a.ServiceAccount = "*" }),
		"no service":                  with(func(a *AccessApproval) { a.Service = "" }),
		"a service with a slash":      with(func(a *AccessApproval) { a.Service = "a/b" }),
		"no time":                     with(func(a *AccessApproval) { a.Time = 0 }),
		"an unknown method":           with(func(a *AccessApproval) { a.Methods = []string{"get"} }),
		"unsorted methods":            with(func(a *AccessApproval) { a.Methods = []string{"POST", "GET"} }),
		"a method twice":              with(func(a *AccessApproval) { a.Methods = []string{"GET", "GET"} }),
		"unsorted paths":              with(func(a *AccessApproval) { a.Paths = []string{"/b", "/a"} }),
		"too many paths":              with(func(a *AccessApproval) { a.Paths = strings.Split("/a /b /c /d /e /f /g /h /i /j /k", " ") }),
		"an approver's e-mail":        with(func(a *AccessApproval) { a.Approver = "ann@example.com" }),
		"both":                        with(func(a *AccessApproval) { a.Addresses = "203.0.113.0/24" }),
	}
	for _, p := range []string{"", "api", "*", "/*", "/api*", "/a*b", "//a", "/a//b", "/./a", "/a/..", "/a/../*", "/a b", "/a,b", "/a%2Fb", "/a?b", "/a#b", "/a\n", "/{*}", "/" + strings.Repeat("a", 200)} {
		bad["the path "+p] = with(func(a *AccessApproval) { a.Paths = []string{p} })
	}
	for _, v := range []string{"203.0.113.7", "203.0.113.7/24", "0.0.0.0/0", "::/0", "::ffff:203.0.113.0/120", "203.0.113.0/33", "2001:DB8::/32", "a/24", "203.0.113.0/024"} {
		bad["the block "+v] = addresses(v)
	}
	for name, a := range bad {
		if err := a.Validate(); err == nil {
			t.Errorf("%s: %s is valid", name, a)
		}
	}
	for _, s := range []string{
		"", "App", "Addresses", "Addresses/", "Pod/a", "App/billing/invoices/web", "App/billing/invoices/web 1", "App/billing/invoices 1 *",
		"App/billing/invoices/web 01 *", "App/billing/invoices/web x *", "App/billing/invoices/web 1 GET  /a", "App/billing/invoices/web/x 1 *", "Addresses/203.0.113.0/24 1",
	} {
		if a, err := ParseAccessApproval(s); err == nil {
			t.Errorf("ParseAccessApproval(%q) = %+v", s, a)
		}
	}
}

func TestSortAccessApprovals(t *testing.T) {
	second := letIn("billing", "api")
	second.Approver = "user_2"
	in := []AccessApproval{letIn("billing", "web"), letIn("billing", "api"), second, {Addresses: "203.0.113.0/24", Approver: "user_01ABC"}}
	want := []AccessApproval{in[3], in[1], in[0]}
	if got := SortAccessApprovals(in); !reflect.DeepEqual(got, want) || ValidAccessApprovals(got) != nil {
		t.Fatalf("SortAccessApprovals = %v (%v), want %v", got, ValidAccessApprovals(got), want)
	}
}
