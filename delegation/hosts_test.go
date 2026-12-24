// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"reflect"
	"strings"
	"testing"
)

func approval(kind, name, host string) HostApproval {
	return HostApproval{Kind: kind, Name: name, Host: host, Approver: "user_01ABC"}
}

func TestHostApprovalValidate(t *testing.T) {
	long := strings.Repeat("a", 63)
	for _, a := range []HostApproval{
		approval("Workload", "web", "api.example.com"),
		approval("EgressPolicy", "web.v2", "a-1.example.co"),
		approval(KindPod, "Web_1.x", "xn--bcher-kva.example"),
		approval("Agent", "web", strings.Join([]string{long, long, long, "example.com"}, ".")),
	} {
		if err := a.Validate(); err != nil {
			t.Errorf("%s: %v", a, err)
		}
		got, err := ParseHostApproval(a.String())
		a.Approver = ""
		if err != nil || got != a {
			t.Errorf("ParseHostApproval(%q) = %+v, %v", a, got, err)
		}
	}
	for name, a := range map[string]HostApproval{
		"no kind":              approval("", "web", "api.example.com"),
		"a plural name":        approval("workloads", "web", "api.example.com"),
		"no name":              approval("Workload", "", "api.example.com"),
		"a name with a slash":  approval("Workload", "a/b", "api.example.com"),
		"a label for a name":   approval("Workload", "Web_1", "api.example.com"),
		"a name with a comma":  approval(KindPod, "a,b", "api.example.com"),
		"a long label":         approval(KindPod, long+"a", "api.example.com"),
		"no host":              approval("Workload", "web", ""),
		"an address":           approval("Workload", "web", "192.0.2.1"),
		"an IPv6 address":      approval("Workload", "web", "2001:db8::1"),
		"a wildcard":           approval("Workload", "web", "*.example.com"),
		"upper case":           approval("Workload", "web", "API.example.com"),
		"a dot at the end":     approval("Workload", "web", "api.example.com."),
		"a port":               approval("Workload", "web", "api.example.com:443"),
		"a URL":                approval("Workload", "web", "https://api.example.com"),
		"one label":            approval("Workload", "web", "localhost"),
		"a line break":         approval("Workload", "web", "api.example.com\n"),
		"a long host":          approval("Workload", "web", strings.Join([]string{long, long, long, long, "com"}, ".")),
		"an approver's e-mail": {Kind: "Workload", Name: "web", Host: "api.example.com", Approver: "ann@example.com"},
		"no approver":          {Kind: "Workload", Name: "web", Host: "api.example.com"},
	} {
		if err := a.Validate(); err == nil {
			t.Errorf("%s: %s is valid", name, a)
		}
	}
	for _, s := range []string{"", "Workload/web", "Workload/web/api.example.com/x", "Workload/web/*.example.com"} {
		if a, err := ParseHostApproval(s); err == nil {
			t.Errorf("ParseHostApproval(%q) = %+v", s, a)
		}
	}
}

func TestSortHostApprovals(t *testing.T) {
	second := approval("Workload", "web", "a.example.com")
	second.Approver = "user_2"
	in := []HostApproval{approval("Workload", "web", "b.example.com"), approval("Workload", "web", "a.example.com"), second, approval("Agent", "z", "z.example.com")}
	want := []HostApproval{in[3], in[1], in[0]}
	if got := SortHostApprovals(in); !reflect.DeepEqual(got, want) || ValidHostApprovals(got) != nil {
		t.Fatalf("SortHostApprovals = %v (%v), want %v", got, ValidHostApprovals(got), want)
	}
}
