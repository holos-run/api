// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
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

	// MaxDashboardURI is the most characters of the URL of a dashboard.
	MaxDashboardURI = 512

	maxObjectID = 253
	// maxPaths is the most fields of an object that a list and the forms can
	// name: a path and a link for each column, and each field of each form.
	maxPaths = 2*maxColumns + MaxForms*maxFields

	// MaxDeletableKinds is the most kinds of ClaimPolicy.object_deletes.
	MaxDeletableKinds = 200
	// MaxRepository is the most characters of the URL of a repository.
	MaxRepository = 512
)

var (
	objectID = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	// objectUID is a UID of Kubernetes.
	objectUID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	// repositoryURL is the URL of a Git repository, with no user, query or
	// fragment.
	repositoryURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?/[A-Za-z0-9._~/%-]+$`)
	// dashboardURL is an https URL with no user and no fragment.
	dashboardURL = regexp.MustCompile(`^https://[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?/[A-Za-z0-9._~/%?&=+-]*$`)
	kindName     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
)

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
		if uid := o.GetObjectUid(); uid != "" && !objectUID.MatchString(uid) {
			return fmt.Errorf("the object %s has the UID %.80q", id, uid)
		}
		if err := checkHolder(o.GetHolder()); err != nil {
			return fmt.Errorf("the object %s: %w", id, err)
		}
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

func checkHolder(h *consolev1.ProjectObject_Holder) error {
	switch v := h.GetHolder().(type) {
	case nil:
		if h != nil {
			return errors.New("its holder is neither a repository nor an object")
		}
	case *consolev1.ProjectObject_Holder_Git:
		if a := v.Git.GetApplication(); len(a) > maxObjectID || !objectID.MatchString(a) {
			return fmt.Errorf("its Application %.80q is not the name of an object", a)
		}
		if r := v.Git.GetRepository(); r != "" && NormalRepository(r) != r {
			return errors.New("its repository is not an https URL with no user")
		}
	case *consolev1.ProjectObject_Holder_Object:
		if k := v.Object.GetKind(); !kindName.MatchString(k) {
			return fmt.Errorf("its owner's kind %.80q is not a kind", k)
		}
		if id := v.Object.GetObjectId(); len(id) > maxObjectID || !objectID.MatchString(id) {
			return fmt.Errorf("its owner %.80q is not the name of an object", id)
		}
	}
	return nil
}

// NormalRepository returns the URL of a Git repository as a report holds it,
// without the user, the password, the query and the fragment, which can hold a
// credential. It is empty for one that is not an https URL.
func NormalRepository(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	if s := u.String(); len(s) <= MaxRepository && repositoryURL.MatchString(s) {
		return s
	}
	return ""
}

// CheckObjectDeletion returns nil when d names one object of one of a
// capability's lists.
func CheckObjectDeletion(d *consolev1.ObjectDeletion) error {
	if id := d.GetCapabilityId(); len(id) > maxName || !resourceName.MatchString(id) {
		return fmt.Errorf("capability_id %.80q is not the ID of a capability", id)
	}
	if err := checkKind(d.GetGroup(), d.GetResource()); err != nil {
		return err
	}
	if id := d.GetObjectId(); len(id) > maxObjectID || !objectID.MatchString(id) {
		return fmt.Errorf("object_id %.80q is not the name of an object", id)
	}
	if uid := d.GetObjectUid(); !objectUID.MatchString(uid) {
		return fmt.Errorf("object_uid %.80q is not the UID of an object", uid)
	}
	return nil
}

// CheckDeletableKinds returns nil when list keeps the rules of
// ClaimPolicy.object_deletes.
func CheckDeletableKinds(list []*consolev1.ClaimPolicy_DeletableKind) error {
	if len(list) > MaxDeletableKinds {
		return fmt.Errorf("%d kinds, more than %d", len(list), MaxDeletableKinds)
	}
	for i, k := range list {
		if err := checkKind(k.GetGroup(), k.GetResource()); err != nil {
			return err
		}
		if i > 0 && cmp.Or(cmp.Compare(list[i-1].GetGroup(), k.GetGroup()), cmp.Compare(list[i-1].GetResource(), k.GetResource())) >= 0 {
			return errors.New("the kinds are not sorted without repeats")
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

// CheckReportedModelBudget returns nil when b keeps the rules of
// ProjectObjectsReport.model_budget. A budget is at most what a share may be.
func CheckReportedModelBudget(b *consolev1.ProjectObjectsReport_ReportedModelBudget) error {
	if v := b.GetDailyAmount(); v != "" {
		if _, err := delegation.ParseModelShareAmount(v); err != nil {
			return fmt.Errorf("the model budget: %w", err)
		}
	}
	v := b.GetDashboardUri()
	if v == "" {
		return nil
	}
	if len(v) > MaxDashboardURI {
		return fmt.Errorf("the URL of the dashboard is longer than %d characters", MaxDashboardURI)
	}
	if !dashboardURL.MatchString(v) {
		return errors.New("the URL of the dashboard is not an https URL with no user and no fragment")
	}
	return nil
}
