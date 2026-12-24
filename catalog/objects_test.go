// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"slices"
	"strings"
	"testing"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

func TestNamedPaths(t *testing.T) {
	l := sites()
	l.Columns = append(l.Columns,
		&consolev1.Capability_ObjectList_Column{Label: "Made", Path: "metadata.creationTimestamp", Format: consolev1.Capability_ObjectList_FORMAT_TIME},
		&consolev1.Capability_ObjectList_Column{Label: "For a time", Path: "spec.temporaryViewers", Format: consolev1.Capability_ObjectList_FORMAT_COUNT})
	form := func(group string, action consolev1.Capability_Form_Action, path string) *consolev1.Capability_Form {
		return &consolev1.Capability_Form{Group: group, Resource: "staticsites", Action: action, Fields: []*consolev1.Capability_Form_Field{{Path: path}}}
	}
	want := []NamedPath{{Path: "metadata.creationTimestamp"}, {Path: "spec.temporaryViewers", CountOnly: true}, {Path: "spec.viewers", CountOnly: true}, {Path: "status.uri"}}
	others := []*consolev1.Capability_Form{
		form("api.holos.run", consolev1.Capability_Form_ACTION_CREATE, "spec.secret"),
		form("other.example.com", consolev1.Capability_Form_ACTION_CHANGE, "spec.secret"),
	}
	if got := NamedPaths(l, others); !slices.Equal(got, want) {
		t.Errorf("with forms of other kinds and one that makes an object: %v, want %v", got, want)
	}
	// A form that changes the viewers shows who they are.
	want[2].CountOnly = false
	if got := NamedPaths(l, append(others, form("api.holos.run", consolev1.Capability_Form_ACTION_CHANGE, "spec.viewers"))); !slices.Equal(got, want) {
		t.Errorf("with the form that shares: %v, want %v", got, want)
	}
	// The order of a count and a text of the same field does not matter.
	l.Columns = append(l.Columns, &consolev1.Capability_ObjectList_Column{Label: "Who", Path: "spec.viewers", Format: consolev1.Capability_ObjectList_FORMAT_TEXT})
	if got := NamedPaths(l, nil); !slices.Equal(got, want) {
		t.Errorf("with a column of the viewers after the count: %v, want %v", got, want)
	}
	slices.Reverse(l.Columns)
	if got := NamedPaths(l, nil); !slices.Equal(got, want) {
		t.Errorf("with a column of the viewers before the count: %v, want %v", got, want)
	}
}

func TestCheckReportedList(t *testing.T) {
	text := func(path, v string) *consolev1.ProjectObject_Field {
		return &consolev1.ProjectObject_Field{Path: path, Value: &consolev1.ProjectObject_Field_StringValue{StringValue: v}}
	}
	list := func(path string, entries ...string) *consolev1.ProjectObject_Field {
		return &consolev1.ProjectObject_Field{Path: path, Value: &consolev1.ProjectObject_Field_ListValue{ListValue: &consolev1.ProjectObject_TextList{Entries: entries}}}
	}
	docs := func() *consolev1.ProjectObjectsReport_ReportedList {
		return &consolev1.ProjectObjectsReport_ReportedList{
			CapabilityId: "static-sites", Group: "api.holos.run", Resource: "staticsites", ObjectCount: 2,
			Objects: []*consolev1.ProjectObjectsReport_ReportedObject{
				{ObjectId: "docs", Fields: []*consolev1.ProjectObject_Field{text("status.uri", "https://docs.example.com"), list("spec.viewers", "ann@example.com")}},
				{ObjectId: "docs.v2"},
			},
		}
	}
	if err := CheckReportedList(docs()); err != nil {
		t.Fatal(err)
	}
	if err := CheckReportedList(&consolev1.ProjectObjectsReport_ReportedList{CapabilityId: "x", Group: "example.com", Resource: "queues", Unreadable: true}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*consolev1.ProjectObjectsReport_ReportedList){
		"no capability":           func(l *consolev1.ProjectObjectsReport_ReportedList) { l.CapabilityId = "" },
		"a core kind":             func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Group, l.Resource = "", "secrets" },
		"unreadable with objects": func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Unreadable = true },
		"a count that is low":     func(l *consolev1.ProjectObjectsReport_ReportedList) { l.ObjectCount = 1 },
		"no name":                 func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[0].ObjectId = "" },
		"an object twice":         func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[1].ObjectId = "docs" },
		"a label":                 func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[0].Fields[0].Path = "metadata.labels" },
		"the whole spec":          func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[0].Fields[0].Path = "spec" },
		"a field twice":           func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[0].Fields[0].Path = "spec.viewers" },
		"no value":                func(l *consolev1.ProjectObjectsReport_ReportedList) { l.Objects[0].Fields[0].Value = nil },
		"a long text": func(l *consolev1.ProjectObjectsReport_ReportedList) {
			l.Objects[0].Fields[0] = text("status.uri", strings.Repeat("x", MaxText+1))
		},
		"many entries": func(l *consolev1.ProjectObjectsReport_ReportedList) {
			l.Objects[0].Fields[1] = list("spec.viewers", make([]string, MaxEntries+1)...)
		},
		"many objects": func(l *consolev1.ProjectObjectsReport_ReportedList) {
			l.Objects = make([]*consolev1.ProjectObjectsReport_ReportedObject, MaxObjects+1)
			l.ObjectCount = MaxObjects + 1
		},
	} {
		l := docs()
		change(l)
		if err := CheckReportedList(l); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckReportedLimits(t *testing.T) {
	limit := func(figure, used, limit, def, max string) *consolev1.ProjectObjectsReport_ReportedLimit {
		return &consolev1.ProjectObjectsReport_ReportedLimit{Figure: figure, Used: used, Limit: limit, DefaultLimit: def, Maximum: max}
	}
	pods := limit("pods", "0", "20", "20", "50")
	cpu := limit("requests.cpu", "2100m", "4", "2", "4")
	if err := CheckReportedLimits([]*consolev1.ProjectObjectsReport_ReportedLimit{pods, cpu}); err != nil {
		t.Error(err)
	}
	for name, list := range map[string][]*consolev1.ProjectObjectsReport_ReportedLimit{
		"unsorted":       {cpu, pods},
		"twice":          {pods, pods},
		"no maximum":     {limit("pods", "0", "20", "20", "")},
		"another form":   {limit("requests.cpu", "0", "2000m", "2", "4")},
		"another figure": {limit("limits.cpu", "0", "2", "2", "4")},
		"another unit":   {limit("requests.memory", "0", "4G", "4Gi", "8Gi")},
	} {
		if err := CheckReportedLimits(list); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
