// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

// The limits of a holos.console.v1.CapabilityUsageReport.
const (
	// UsageDays is how many days a broker reports: the day it is, in UTC, and
	// the ones before it.
	UsageDays = 7
	// MaxUsageKinds is the most kinds of a day, counted and not counted.
	MaxUsageKinds = 500
	// MaxUsageBytes is the most bytes of protobuf JSON of a report.
	MaxUsageBytes = 256 << 10
	// UsageDayFormat is the form of a day, for the package time.
	UsageDayFormat = time.DateOnly
)

var usageProject = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// CheckKind returns nil when group and resource name a kind that a capability
// can offer. No kind of Kubernetes is one.
func CheckKind(group, resource string) error { return checkKind(group, resource) }

type usageKind struct{ capability, group, resource string }

func usageKindOf(k *consolev1.CapabilityUsageReport_ReportedKind) usageKind {
	return usageKind{k.GetCapabilityId(), k.GetGroup(), k.GetResource()}
}

// CheckUsageReport returns nil when r keeps the rules of
// CapabilityUsageReport. It does not compare its times with a clock, nor its
// size with MaxUsageBytes.
func CheckUsageReport(r *consolev1.CapabilityUsageReport) error {
	if _, err := time.Parse(UsageDayFormat, r.GetDay()); err != nil {
		return fmt.Errorf("day %.80q is not a day", r.GetDay())
	}
	if r.GetReportTime() == nil || !r.GetReportTime().IsValid() {
		return errors.New("no report_time")
	}
	if n := len(r.GetKinds()) + len(r.GetNotCounted()); n > MaxUsageKinds {
		return fmt.Errorf("%d kinds, more than %d", n, MaxUsageKinds)
	}
	// counted has each kind of the report, and whether it was counted.
	counted := map[usageKind]bool{}
	for i, k := range append(append([]*consolev1.CapabilityUsageReport_ReportedKind(nil), r.GetKinds()...), r.GetNotCounted()...) {
		if id := k.GetCapabilityId(); len(id) > maxName || !resourceName.MatchString(id) {
			return fmt.Errorf("capability_id %.80q is not the ID of a capability", id)
		}
		if err := checkKind(k.GetGroup(), k.GetResource()); err != nil {
			return err
		}
		if _, ok := counted[usageKindOf(k)]; ok {
			return fmt.Errorf("the kind %s.%s of the capability %s is there twice", k.GetResource(), k.GetGroup(), k.GetCapabilityId())
		}
		counted[usageKindOf(k)] = i < len(r.GetKinds())
	}
	type project struct {
		id     string
		source consolev1.ProjectObjectsReport_Source
	}
	projects := map[project]bool{}
	for _, p := range r.GetProjects() {
		if !usageProject.MatchString(p.GetProjectId()) {
			return fmt.Errorf("project_id %.80q is not the ID of a project", p.GetProjectId())
		}
		if s := p.GetSource(); s != consolev1.ProjectObjectsReport_SOURCE_CONSOLE && s != consolev1.ProjectObjectsReport_SOURCE_GIT {
			return fmt.Errorf("the project %s has the source %s", p.GetProjectId(), s)
		}
		if k := (project{p.GetProjectId(), p.GetSource()}); projects[k] {
			return fmt.Errorf("the project %s is there twice", p.GetProjectId())
		} else {
			projects[k] = true
		}
		seen := map[usageKind]bool{}
		once := func(k *consolev1.CapabilityUsageReport_ReportedKind) error {
			u := usageKindOf(k)
			if !counted[u] {
				return fmt.Errorf("the project %s has a kind that is not among the counted ones", p.GetProjectId())
			}
			if seen[u] {
				return fmt.Errorf("the project %s has the kind %s.%s of the capability %s twice", p.GetProjectId(), u.resource, u.group, u.capability)
			}
			seen[u] = true
			return nil
		}
		for _, c := range p.GetCounts() {
			if err := once(c.GetKind()); err != nil {
				return err
			}
			if c.GetCount() < 1 {
				return fmt.Errorf("the project %s has the count %d", p.GetProjectId(), c.GetCount())
			}
		}
		for _, k := range p.GetNotCounted() {
			if err := once(k); err != nil {
				return err
			}
		}
	}
	return nil
}
