// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"reflect"
	"testing"
)

func raise(figure, value string) LimitRaise {
	return LimitRaise{Figure: figure, Value: value, Raiser: "user_01ABC"}
}

func TestParseLimit(t *testing.T) {
	for _, tt := range []struct {
		figure, in string
		want       int64
		out        string
	}{
		{"requests.cpu", "4", 4000, "4"},
		{"requests.cpu", "2500m", 2500, "2500m"},
		{"requests.cpu", "4000m", 4000, "4"},
		{"requests.cpu", "0", 0, "0"},
		{"requests.memory", "16Gi", 16384, "16Gi"},
		{"limits.memory", "1536Mi", 1536, "1536Mi"},
		{"requests.storage", "2048Mi", 2048, "2Gi"},
		{"requests.storage", "0", 0, "0"},
		{"requests.storage", "0Gi", 0, "0"},
		{"pods", "50", 50, "50"},
		{"count/clusters.postgresql.cnpg.io", "3", 3, "3"},
	} {
		n, err := ParseLimit(tt.figure, tt.in)
		if err != nil || n != tt.want {
			t.Errorf("ParseLimit(%s, %s) = %d, %v, want %d", tt.figure, tt.in, n, err, tt.want)
		}
		if got := FormatLimit(tt.figure, n); got != tt.out {
			t.Errorf("FormatLimit(%s, %d) = %s, want %s", tt.figure, n, got, tt.out)
		}
	}
	for _, tt := range [][2]string{
		{"requests.cpu", ""}, {"requests.cpu", "m"}, {"requests.cpu", "-1"}, {"requests.cpu", "0.5"}, {"requests.cpu", "4Gi"}, {"requests.cpu", "+4"},
		{"requests.memory", "16"}, {"requests.memory", "16G"}, {"requests.memory", "16gi"}, {"requests.memory", "1Ti"}, {"requests.memory", "Gi"}, {"requests.memory", "1e3Gi"},
		{"pods", "5m"}, {"pods", "05"}, {"pods", "1000000000"}, {"pods", " 5"}, {"pods", "5\n"}, {"pods", "٥"},
		{"limits.cpu", "4"}, {"services", "4"}, {"", "4"}, {"count/", "4"}, {"count/pods", "4"}, {"count/Clusters.postgresql.cnpg.io", "4"}, {"count/a.b\n", "4"},
	} {
		if n, err := ParseLimit(tt[0], tt[1]); err == nil {
			t.Errorf("ParseLimit(%q, %q) = %d", tt[0], tt[1], n)
		}
	}
}

func TestLimitRaiseValidate(t *testing.T) {
	for _, r := range []LimitRaise{raise("requests.cpu", "2500m"), raise("limits.memory", "12Gi"), raise("count/workloads.capabilities.holos.run", "20")} {
		if err := r.Validate(); err != nil {
			t.Errorf("%v: %v", r, err)
		}
	}
	for name, r := range map[string]LimitRaise{
		"no limit":            raise("pods", "0"),
		"another form":        raise("requests.cpu", "4000m"),
		"no figure":           raise("", "4"),
		"no value":            raise("pods", ""),
		"no raiser":           {Figure: "pods", Value: "4"},
		"a raiser's e-mail":   {Figure: "pods", Value: "4", Raiser: "ann@example.com"},
		"a figure of no kind": raise("count/x", "4"),
	} {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: %v is valid", name, r)
		}
	}
}

func TestSortLimitRaises(t *testing.T) {
	in := []LimitRaise{raise("requests.cpu", "4"), raise("count/a.example.com", "4"), raise("pods", "4")}
	want := []LimitRaise{in[1], in[2], in[0]}
	if got := SortLimitRaises(in); !reflect.DeepEqual(got, want) || ValidLimitRaises(got) != nil {
		t.Fatalf("SortLimitRaises = %v (%v), want %v", got, ValidLimitRaises(got), want)
	}
}
