// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"strings"
	"testing"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

func sites() *consolev1.Capability_ObjectList {
	return &consolev1.Capability_ObjectList{Group: "api.holos.run", Resource: "staticsites", Columns: []*consolev1.Capability_ObjectList_Column{
		{Label: "Site", Path: "metadata.name", LinkPath: "status.uri", Format: consolev1.Capability_ObjectList_FORMAT_TEXT},
		{Label: "Shared with", Path: "spec.viewers", Format: consolev1.Capability_ObjectList_FORMAT_COUNT},
	}}
}

func TestCheckList(t *testing.T) {
	if err := CheckList(sites()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*consolev1.Capability_ObjectList){
		"no group":          func(l *consolev1.Capability_ObjectList) { l.Group = "" },
		"a core group":      func(l *consolev1.Capability_ObjectList) { l.Group, l.Resource = "apps", "deployments" },
		"a group of k8s.io": func(l *consolev1.Capability_ObjectList) { l.Group = "rbac.authorization.k8s.io" },
		"a subresource":     func(l *consolev1.Capability_ObjectList) { l.Resource = "staticsites/status" },
		"no columns":        func(l *consolev1.Capability_ObjectList) { l.Columns = nil },
		"too many columns": func(l *consolev1.Capability_ObjectList) {
			l.Columns = make([]*consolev1.Capability_ObjectList_Column, 13)
		},
		"no label":            func(l *consolev1.Capability_ObjectList) { l.Columns[0].Label = "" },
		"a long label":        func(l *consolev1.Capability_ObjectList) { l.Columns[0].Label = strings.Repeat("é", 64) },
		"an index":            func(l *consolev1.Capability_ObjectList) { l.Columns[0].Path = "spec.viewers[0]" },
		"an annotation":       func(l *consolev1.Capability_ObjectList) { l.Columns[0].Path = "metadata.annotations" },
		"the whole status":    func(l *consolev1.Capability_ObjectList) { l.Columns[0].Path = "status" },
		"an empty name":       func(l *consolev1.Capability_ObjectList) { l.Columns[0].Path = "status..uri" },
		"a line after a path": func(l *consolev1.Capability_ObjectList) { l.Columns[0].Path = "status.uri\n" },
		"a link to a name":    func(l *consolev1.Capability_ObjectList) { l.Columns[0].LinkPath = "metadata.name" },
		"no format":           func(l *consolev1.Capability_ObjectList) { l.Columns[0].Format = 0 },
		"another format":      func(l *consolev1.Capability_ObjectList) { l.Columns[0].Format = 99 },
	} {
		l := sites()
		change(l)
		if err := CheckList(l); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func queue() *consolev1.Capability_Form {
	return &consolev1.Capability_Form{
		FormId: "new-queue", Title: "New queue", Group: "example.com", Resource: "queues", Action: consolev1.Capability_Form_ACTION_CREATE,
		Fields: []*consolev1.Capability_Form_Field{
			{Label: "Name", Input: consolev1.Capability_Form_INPUT_TEXT, Path: "metadata.name"},
			{Label: "Keep for", Input: consolev1.Capability_Form_INPUT_CHOICE, Path: "spec.days", Choices: []*consolev1.Capability_Form_Choice{
				{Value: &consolev1.Capability_Form_Choice_IntegerValue{IntegerValue: 7}, Label: "A week"},
				{Value: &consolev1.Capability_Form_Choice_StringValue{StringValue: "ever"}},
			}},
			{Label: "Readers", Input: consolev1.Capability_Form_INPUT_EMAIL_LIST, Path: "spec.readers", HelpText: "Who can read it."},
		},
	}
}

func TestCheckForm(t *testing.T) {
	if err := CheckForm(queue()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*consolev1.Capability_Form){
		"no ID":                    func(f *consolev1.Capability_Form) { f.FormId = "" },
		"no title":                 func(f *consolev1.Capability_Form) { f.Title = "" },
		"a Secret":                 func(f *consolev1.Capability_Form) { f.Group, f.Resource = "", "secrets" },
		"no action":                func(f *consolev1.Capability_Form) { f.Action = 0 },
		"no fields":                func(f *consolev1.Capability_Form) { f.Fields = nil },
		"no name for a new one":    func(f *consolev1.Capability_Form) { f.Fields = f.Fields[1:] },
		"a change of the name":     func(f *consolev1.Capability_Form) { f.Action = consolev1.Capability_Form_ACTION_CHANGE },
		"a name that is a number":  func(f *consolev1.Capability_Form) { f.Fields[0].Input = consolev1.Capability_Form_INPUT_NUMBER },
		"the status":               func(f *consolev1.Capability_Form) { f.Fields[2].Path = "status.state" },
		"a label of the object":    func(f *consolev1.Capability_Form) { f.Fields[2].Path = "metadata.labels" },
		"a field twice":            func(f *consolev1.Capability_Form) { f.Fields[2].Path = "spec.days" },
		"a field inside another":   func(f *consolev1.Capability_Form) { f.Fields[2].Path = "spec.days.most" },
		"no input":                 func(f *consolev1.Capability_Form) { f.Fields[2].Input = 0 },
		"no choices":               func(f *consolev1.Capability_Form) { f.Fields[1].Choices = nil },
		"choices of a text":        func(f *consolev1.Capability_Form) { f.Fields[2].Choices = f.Fields[1].Choices },
		"a choice with no value":   func(f *consolev1.Capability_Form) { f.Fields[1].Choices[0].Value = nil },
		"a help text that is long": func(f *consolev1.Capability_Form) { f.Fields[2].HelpText = strings.Repeat("x", 513) },
	} {
		f := queue()
		change(f)
		if err := CheckForm(f); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	f := queue()
	f.Fields[2].Path = "spec.daysOff"
	if err := CheckForm(f); err != nil {
		t.Errorf("two paths with one start: %v", err)
	}
}

func TestViewBytes(t *testing.T) {
	n, err := ViewBytes([]*consolev1.Capability_ObjectList{sites()}, []*consolev1.Capability_Form{queue()})
	if err != nil || n < 200 || n > MaxViewBytes {
		t.Fatalf("%d, %v", n, err)
	}
}
