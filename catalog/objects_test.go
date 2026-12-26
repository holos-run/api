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

func TestCheckReportedModelBudget(t *testing.T) {
	type budget = consolev1.ProjectObjectsReport_ReportedModelBudget
	const page = "https://perses.example.com/projects/checkout/dashboards/app"
	for _, b := range []*budget{
		nil,
		{},
		{DailyAmount: "10.00", DashboardUri: page},
		{DailyAmount: "40000.00"},
		{DashboardUri: page + "?start=24h"},
	} {
		if err := CheckReportedModelBudget(b); err != nil {
			t.Errorf("CheckReportedModelBudget(%v) = %v", b, err)
		}
	}
	for _, b := range []*budget{
		{DailyAmount: "10"},
		{DailyAmount: "0.00"},
		{DailyAmount: "40000.01"},
		{DashboardUri: "http://perses.example.com/"},
		{DashboardUri: "javascript:alert(1)"},
		{DashboardUri: "https://someone@perses.example.com/"},
		{DashboardUri: "https://perses.example.com/#a"},
		{DashboardUri: "https://perses.example.com/\"onclick"},
		{DashboardUri: page + strings.Repeat("a", MaxDashboardURI)},
	} {
		if err := CheckReportedModelBudget(b); err == nil {
			t.Errorf("CheckReportedModelBudget(%v) = nil", b)
		}
	}
}

func TestHolder(t *testing.T) {
	list := func(change func(*consolev1.ProjectObjectsReport_ReportedObject)) *consolev1.ProjectObjectsReport_ReportedList {
		o := &consolev1.ProjectObjectsReport_ReportedObject{ObjectId: "orders", ObjectUid: "5f0c7a44-6d9c-4f0b-9b1f-0d3b5d6b7a10"}
		change(o)
		return &consolev1.ProjectObjectsReport_ReportedList{CapabilityId: "databases", Group: "capabilities.holos.run", Resource: "databases", ObjectCount: 1, Objects: []*consolev1.ProjectObjectsReport_ReportedObject{o}}
	}
	git := func(app, repository string) func(*consolev1.ProjectObjectsReport_ReportedObject) {
		return func(o *consolev1.ProjectObjectsReport_ReportedObject) {
			o.Holder = &consolev1.ProjectObject_Holder{Holder: &consolev1.ProjectObject_Holder_Git{Git: &consolev1.ProjectObject_Holder_GitSource{Application: app, Repository: repository}}}
		}
	}
	owner := func(kind, id string) func(*consolev1.ProjectObjectsReport_ReportedObject) {
		return func(o *consolev1.ProjectObjectsReport_ReportedObject) {
			o.Holder = &consolev1.ProjectObject_Holder{Holder: &consolev1.ProjectObject_Holder_Object{Object: &consolev1.ProjectObject_Holder_OwnerObject{Kind: kind, ObjectId: id}}}
		}
	}
	for name, c := range map[string]struct {
		change func(*consolev1.ProjectObjectsReport_ReportedObject)
		ok     bool
	}{
		"nothing":                 {func(*consolev1.ProjectObjectsReport_ReportedObject) {}, true},
		"no UID":                  {func(o *consolev1.ProjectObjectsReport_ReportedObject) { o.ObjectUid = "" }, true},
		"another UID":             {func(o *consolev1.ProjectObjectsReport_ReportedObject) { o.ObjectUid = "orders" }, false},
		"a repository":            {git("demo", "https://github.com/my-org/demo.git"), true},
		"a repository unread":     {git("demo", ""), true},
		"no Application":          {git("", "https://github.com/my-org/demo"), false},
		"a repository with a key": {git("demo", "https://me:secret@github.com/my-org/demo"), false},
		"a repository over SSH":   {git("demo", "git@github.com:my-org/demo"), false},
		"an object":               {owner("Preview", "app-pr-1"), true},
		"an object of no kind":    {owner("", "app-pr-1"), false},
		"an object with no name":  {owner("Preview", ""), false},
		"an empty holder":         {func(o *consolev1.ProjectObjectsReport_ReportedObject) { o.Holder = &consolev1.ProjectObject_Holder{} }, false},
	} {
		if err := CheckReportedList(list(c.change)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNormalRepository(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/my-org/demo.git":             "https://github.com/my-org/demo.git",
		"https://me:secret@github.com/my-org/demo?t=x#y": "https://github.com/my-org/demo",
		"https://git.example.com:8443/a/b":               "https://git.example.com:8443/a/b",
		"git@github.com:my-org/demo.git":                 "",
		"ssh://git@github.com/my-org/demo":               "",
		"http://github.com/my-org/demo":                  "",
		"https://github.com":                             "",
		"https://github.com/" + strings.Repeat("a", 600): "",
	} {
		if got := NormalRepository(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestCheckObjectDeletion(t *testing.T) {
	good := func() *consolev1.ObjectDeletion {
		return &consolev1.ObjectDeletion{CapabilityId: "databases", Group: "capabilities.holos.run", Resource: "databases", ObjectId: "orders", ObjectUid: "5f0c7a44-6d9c-4f0b-9b1f-0d3b5d6b7a10"}
	}
	if err := CheckObjectDeletion(good()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*consolev1.ObjectDeletion){
		"no capability": func(d *consolev1.ObjectDeletion) { d.CapabilityId = "" },
		"no group":      func(d *consolev1.ObjectDeletion) { d.Group = "" },
		"a kind":        func(d *consolev1.ObjectDeletion) { d.Resource = "Database" },
		"no name":       func(d *consolev1.ObjectDeletion) { d.ObjectId = "" },
		"every name":    func(d *consolev1.ObjectDeletion) { d.ObjectId = "*" },
		"no UID":        func(d *consolev1.ObjectDeletion) { d.ObjectUid = "" },
	} {
		d := good()
		change(d)
		if CheckObjectDeletion(d) == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestCheckDeletableKinds(t *testing.T) {
	kinds := func(names ...string) (list []*consolev1.ClaimPolicy_DeletableKind) {
		for _, n := range names {
			resource, group, _ := strings.Cut(n, ".")
			list = append(list, &consolev1.ClaimPolicy_DeletableKind{Group: group, Resource: resource})
		}
		return list
	}
	for name, c := range map[string]struct {
		list []*consolev1.ClaimPolicy_DeletableKind
		ok   bool
	}{
		"none":     {nil, true},
		"sorted":   {kinds("staticsites.api.holos.run", "caches.capabilities.holos.run", "databases.capabilities.holos.run"), true},
		"repeated": {kinds("caches.capabilities.holos.run", "caches.capabilities.holos.run"), false},
		"unsorted": {kinds("databases.capabilities.holos.run", "caches.capabilities.holos.run"), false},
		"no group": {kinds("pods"), false},
	} {
		if err := CheckDeletableKinds(c.list); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
