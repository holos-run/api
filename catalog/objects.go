// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/holos-run/api/delegation"
	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

// The limits of a holos.console.v1.ProjectObjectsReport.
const (
	// MaxObjects is the most objects of a list.
	MaxObjects = 500
	// MaxReportBytes is the most bytes of protobuf JSON of a report.
	MaxReportBytes = 256 << 10
	// MaxText is the most characters of a text of a field.
	MaxText = 1024
	// MaxEntries is the most entries of a field that holds a list.
	MaxEntries = 200

	maxObjectID = 253
	// maxPaths is the most fields of an object that a list and the forms can
	// name: a path and a link for each column, and each field of each form.
	maxPaths = 2*maxColumns + MaxForms*maxFields
)

var objectID = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)

// NamedPath is one field of an object that a broker reports.
type NamedPath struct {
	Path string
	// CountOnly says that the console shows the number of entries alone, so
	// no entry leaves the cluster.
	CountOnly bool
}

// NamedPaths returns the fields of an object that l and the forms of its
// capability that change an object of its kind name, sorted by path. It leaves
// out metadata.name, which a report has as the object's ID. A field that is
// not among them stays on the cluster.
func NamedPaths(l *consolev1.Capability_ObjectList, forms []*consolev1.Capability_Form) []NamedPath {
	countOnly := map[string]bool{}
	add := func(path string, count bool) {
		if path == "" || path == "metadata.name" {
			return
		}
		held, ok := countOnly[path]
		countOnly[path] = count && (held || !ok)
	}
	for _, c := range l.GetColumns() {
		add(c.GetPath(), c.GetFormat() == consolev1.Capability_ObjectList_FORMAT_COUNT)
		add(c.GetLinkPath(), false)
	}
	for _, f := range forms {
		if f.GetAction() != consolev1.Capability_Form_ACTION_CHANGE || f.GetGroup() != l.GetGroup() || f.GetResource() != l.GetResource() {
			continue
		}
		for _, d := range f.GetFields() {
			add(d.GetPath(), false)
		}
	}
	out := make([]NamedPath, 0, len(countOnly))
	for p, c := range countOnly {
		out = append(out, NamedPath{Path: p, CountOnly: c})
	}
	slices.SortFunc(out, func(a, b NamedPath) int { return cmp.Compare(a.Path, b.Path) })
	return out
}

// CheckReportedList returns nil when l keeps the rules of
// ProjectObjectsReport.ReportedList.
func CheckReportedList(l *consolev1.ProjectObjectsReport_ReportedList) error {
	if id := l.GetCapabilityId(); len(id) > maxName || !resourceName.MatchString(id) {
		return fmt.Errorf("capability_id %.80q is not the ID of a capability", id)
	}
	if err := checkKind(l.GetGroup(), l.GetResource()); err != nil {
		return err
	}
	n := len(l.GetObjects())
	switch {
	case l.GetUnreadable() && (n > 0 || l.GetObjectCount() != 0):
		return errors.New("a list that is not readable has objects")
	case n > MaxObjects:
		return fmt.Errorf("%d objects, more than %d", n, MaxObjects)
	case int(l.GetObjectCount()) < n:
		return fmt.Errorf("object_count %d is less than the %d objects", l.GetObjectCount(), n)
	}
	seen := make(map[string]bool, n)
	for _, o := range l.GetObjects() {
		id := o.GetObjectId()
		if len(id) > maxObjectID || !objectID.MatchString(id) {
			return fmt.Errorf("object_id %.80q is not the name of an object", id)
		}
		if seen[id] {
			return fmt.Errorf("the object %s is there twice", id)
		}
		seen[id] = true
		if len(o.GetFields()) > maxPaths {
			return fmt.Errorf("the object %s has %d fields", id, len(o.GetFields()))
		}
		paths := make(map[string]bool, len(o.GetFields()))
		for _, f := range o.GetFields() {
			if err := checkObjectField(f); err != nil {
				return fmt.Errorf("the object %s: %w", id, err)
			}
			if paths[f.GetPath()] {
				return fmt.Errorf("the object %s has the field %s twice", id, f.GetPath())
			}
			paths[f.GetPath()] = true
		}
	}
	return nil
}

func checkObjectField(f *consolev1.ProjectObject_Field) error {
	if err := checkPath("path", f.GetPath(), columnPath); err != nil {
		return err
	}
	switch v := f.GetValue().(type) {
	case nil:
		return fmt.Errorf("the field %s has no value", f.GetPath())
	case *consolev1.ProjectObject_Field_StringValue:
		return checkText("the field "+f.GetPath(), v.StringValue, 0, MaxText)
	case *consolev1.ProjectObject_Field_EntryCount:
		if v.EntryCount < 0 {
			return fmt.Errorf("the field %s has %d entries", f.GetPath(), v.EntryCount)
		}
	case *consolev1.ProjectObject_Field_ListValue:
		entries := v.ListValue.GetEntries()
		if len(entries) > MaxEntries {
			return fmt.Errorf("the field %s has %d entries, more than %d", f.GetPath(), len(entries), MaxEntries)
		}
		for _, e := range entries {
			if utf8.RuneCountInString(e) > MaxText {
				return fmt.Errorf("an entry of the field %s is longer than %d characters", f.GetPath(), MaxText)
			}
		}
	}
	return nil
}

// CheckReportedLimits returns nil when list keeps the rules of
// ProjectObjectsReport.limits.
func CheckReportedLimits(list []*consolev1.ProjectObjectsReport_ReportedLimit) error {
	if len(list) > delegation.MaxLimitRaises {
		return fmt.Errorf("%d limits, more than %d", len(list), delegation.MaxLimitRaises)
	}
	for i, l := range list {
		f := l.GetFigure()
		for _, v := range []string{l.GetUsed(), l.GetLimit(), l.GetDefaultLimit(), l.GetMaximum()} {
			n, err := delegation.ParseLimit(f, v)
			if err != nil {
				return err
			}
			if want := delegation.FormatLimit(f, n); v != want {
				return fmt.Errorf("%s %s is not written as %s", f, v, want)
			}
		}
		if i > 0 && list[i-1].GetFigure() >= f {
			return errors.New("the limits are not sorted without repeats")
		}
	}
	return nil
}
