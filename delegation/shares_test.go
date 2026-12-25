// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"reflect"
	"strings"
	"testing"
)

func share(kind, name, amount string) ModelShare {
	return ModelShare{Kind: kind, Name: name, Amount: amount, Setter: "user_01ABC"}
}

func TestModelShareValidate(t *testing.T) {
	for amount, cents := range map[string]int64{"0.01": 1, "0.50": 50, "2.50": 250, "10.00": 1000, "40000.00": MaxModelShareCents} {
		s := share("Agent", "web.v2", amount)
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s, err)
		}
		if got, err := s.Cents(); err != nil || got != cents || FormatModelShareAmount(cents) != amount {
			t.Errorf("%s has %d cents, %v, want %d", amount, got, err, cents)
		}
		got, err := ParseModelShare(s.String())
		s.Setter = ""
		if err != nil || got != s {
			t.Errorf("ParseModelShare(%q) = %+v, %v", s, got, err)
		}
	}
	for name, s := range map[string]ModelShare{
		"no kind":             share("", "web", "1.00"),
		"a plural name":       share("workloads", "web", "1.00"),
		"no name":             share("Workload", "", "1.00"),
		"a name with a slash": share("Workload", "a/b", "1.00"),
		"a name with a comma": share("Workload", "a,b", "1.00"),
		"a long name":         share("Workload", strings.Repeat("a", 254), "1.00"),
		"nothing":             share("Workload", "web", "0.00"),
		"no amount":           share("Workload", "web", ""),
		"less than nothing":   share("Workload", "web", "-1.00"),
		"no cents":            share("Workload", "web", "1"),
		"one digit":           share("Workload", "web", "1.5"),
		"a part of a cent":    share("Workload", "web", "1.005"),
		"a leading zero":      share("Workload", "web", "01.00"),
		"another sign":        share("Workload", "web", "1,00"),
		"a currency":          share("Workload", "web", "$1.00"),
		"a line break":        share("Workload", "web", "1.00\n"),
		"too much":            share("Workload", "web", "40000.01"),
		"a setter's e-mail":   {Kind: "Workload", Name: "web", Amount: "1.00", Setter: "ann@example.com"},
		"no setter":           {Kind: "Workload", Name: "web", Amount: "1.00"},
	} {
		if err := s.Validate(); err == nil {
			t.Errorf("%s: %s is valid", name, s)
		}
	}
	for _, v := range []string{"", "Workload/web", "Workload/web/1.00/x", "Workload/web/1"} {
		if s, err := ParseModelShare(v); err == nil {
			t.Errorf("ParseModelShare(%q) = %+v", v, s)
		}
	}
}

func TestSortModelShares(t *testing.T) {
	in := []ModelShare{share("Workload", "web", "1.00"), share("Agent", "z", "3.00"), share("Workload", "api", "2.00")}
	want := []ModelShare{in[1], in[2], in[0]}
	if got := SortModelShares(in); !reflect.DeepEqual(got, want) || ValidModelShares(got) != nil {
		t.Fatalf("SortModelShares = %v (%v), want %v", got, ValidModelShares(got), want)
	}
}
