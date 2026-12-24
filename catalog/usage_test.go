// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"fmt"
	"testing"

	"google.golang.org/protobuf/types/known/timestamppb"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

func TestCheckUsageReport(t *testing.T) {
	type (
		kind    = consolev1.CapabilityUsageReport_ReportedKind
		count   = consolev1.CapabilityUsageReport_ReportedCount
		project = consolev1.CapabilityUsageReport_ReportedProject
		report  = consolev1.CapabilityUsageReport
	)
	sites := func() *kind {
		return &kind{CapabilityId: "static-sites", Group: "api.holos.run", Resource: "staticsites"}
	}
	caches := func() *kind { return &kind{CapabilityId: "caches", Group: "example.com", Resource: "caches"} }
	queues := func() *kind { return &kind{CapabilityId: "queues", Group: "example.com", Resource: "queues"} }
	good := func() *report {
		return &report{
			Day: "2026-01-31", ReportTime: timestamppb.Now(),
			Kinds: []*kind{caches(), sites()}, NotCounted: []*kind{queues()},
			Projects: []*project{
				{ProjectId: "docs", Source: consolev1.ProjectObjectsReport_SOURCE_CONSOLE, Counts: []*count{{KindNumber: 2, Count: 3}}, NotCountedKindNumbers: []int32{1}},
				{ProjectId: "docs", Source: consolev1.ProjectObjectsReport_SOURCE_GIT},
			},
		}
	}
	if err := CheckUsageReport(good()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*report){
		"no day":                          func(r *report) { r.Day = "" },
		"no such day":                     func(r *report) { r.Day = "2026-02-31" },
		"no time":                         func(r *report) { r.ReportTime = nil },
		"no capability":                   func(r *report) { r.Kinds[0].CapabilityId = "" },
		"a core kind":                     func(r *report) { r.NotCounted[0] = &kind{CapabilityId: "x", Resource: "secrets"} },
		"a kind of Kubernetes":            func(r *report) { r.NotCounted[0].Group = "networking.k8s.io" },
		"a kind twice":                    func(r *report) { r.NotCounted = append(r.NotCounted, queues()) },
		"a kind counted and not counted":  func(r *report) { r.NotCounted = append(r.NotCounted, sites()) },
		"text in a project ID":            func(r *report) { r.Projects[0].ProjectId = "a b" },
		"no source":                       func(r *report) { r.Projects[0].Source = 0 },
		"a project twice":                 func(r *report) { r.Projects[1].Source = consolev1.ProjectObjectsReport_SOURCE_CONSOLE },
		"a zero":                          func(r *report) { r.Projects[0].Counts[0].Count = 0 },
		"a count of an unknown kind":      func(r *report) { r.Projects[0].Counts[0].KindNumber = 3 },
		"a count of no kind":              func(r *report) { r.Projects[0].Counts[0].KindNumber = 0 },
		"a count twice":                   func(r *report) { r.Projects[0].Counts = append(r.Projects[0].Counts, r.Projects[0].Counts[0]) },
		"a count and not counted":         func(r *report) { r.Projects[0].NotCountedKindNumbers[0] = 2 },
		"a project's own not counted one": func(r *report) { r.Projects[0].NotCountedKindNumbers[0] = 3 },
		"many kinds": func(r *report) {
			for i := range MaxUsageKinds {
				r.NotCounted = append(r.NotCounted, &kind{CapabilityId: "x", Group: "example.com", Resource: fmt.Sprintf("r%d", i)})
			}
		},
	} {
		r := good()
		change(r)
		if err := CheckUsageReport(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
