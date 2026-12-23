// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"testing"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

func TestCheckFormChange(t *testing.T) {
	text := func(path, s string) *consolev1.FormChange_Value {
		return &consolev1.FormChange_Value{Path: path, Value: &consolev1.FormChange_Value_StringValue{StringValue: s}}
	}
	number := func(path string, n int64) *consolev1.FormChange_Value {
		return &consolev1.FormChange_Value{Path: path, Value: &consolev1.FormChange_Value_IntegerValue{IntegerValue: n}}
	}
	emails := func(path string, e ...string) *consolev1.FormChange_Value {
		return &consolev1.FormChange_Value{Path: path, Value: &consolev1.FormChange_Value_EmailListValue{EmailListValue: &consolev1.FormChange_EmailList{Emails: e}}}
	}
	entry := func(path, e string) *consolev1.FormChange_AddEntry {
		return &consolev1.FormChange_AddEntry{AddEntry: &consolev1.FormChange_Entry{Path: path, Email: e}}
	}
	share := &consolev1.Capability_Form{
		FormId: "share", Title: "Share", Group: "api.holos.run", Resource: "staticsites", Action: consolev1.Capability_Form_ACTION_CHANGE,
		Fields: []*consolev1.Capability_Form_Field{
			{Label: "Email addresses", Input: consolev1.Capability_Form_INPUT_EMAIL_LIST, Path: "spec.viewers"},
			{Label: "Public", Input: consolev1.Capability_Form_INPUT_YES_NO, Path: "spec.public"},
			{Label: "Copies", Input: consolev1.Capability_Form_INPUT_NUMBER, Path: "spec.copies"},
			{Label: "Title", Input: consolev1.Capability_Form_INPUT_TEXT, Path: "spec.title"},
		},
	}
	queues := queue()
	change := func(form string, vs ...*consolev1.FormChange_Value) *consolev1.FormChange {
		return &consolev1.FormChange{CapabilityId: "x", FormId: form, ObjectId: "docs", Values: vs}
	}
	yes := &consolev1.FormChange_Value{Path: "spec.public", Value: &consolev1.FormChange_Value_BoolValue{BoolValue: true}}
	add := change("share")
	add.EntryChange = entry("spec.viewers", "ann@example.com")
	remove := change("share")
	remove.EntryChange = &consolev1.FormChange_RemoveEntry{RemoveEntry: &consolev1.FormChange_Entry{Path: "spec.viewers", Email: "ann@example.com"}}
	for name, c := range map[string]*consolev1.FormChange{
		"an entry": add, "an entry removed": remove, "values": change("share", yes, number("spec.copies", 0), text("spec.title", "")),
	} {
		if err := CheckFormChange(share, c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]*consolev1.FormChange{
		"a new object":            change("new-queue", number("spec.days", 7), emails("spec.readers", "ann@example.com")),
		"a choice that is a text": change("new-queue", text("spec.days", "ever")),
		"a name alone":            change("new-queue"),
	} {
		if err := CheckFormChange(queues, c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	with := func(form string, change func(*consolev1.FormChange)) *consolev1.FormChange {
		c := &consolev1.FormChange{FormId: form, ObjectId: "docs"}
		change(c)
		return c
	}
	for name, tc := range map[string]struct {
		form *consolev1.Capability_Form
		c    *consolev1.FormChange
	}{
		"another form":                  {share, change("other", yes)},
		"no object":                     {share, with("share", func(c *consolev1.FormChange) { c.ObjectId, c.Values = "", []*consolev1.FormChange_Value{yes} })},
		"a path as a name":              {share, with("share", func(c *consolev1.FormChange) { c.ObjectId, c.Values = "../x", []*consolev1.FormChange_Value{yes} })},
		"nothing":                       {share, change("share")},
		"a field that the form has not": {share, change("share", text("spec.owner", "x"))},
		"the name as a field":           {queues, change("new-queue", text("metadata.name", "x"))},
		"a field twice":                 {share, change("share", yes, yes)},
		"no value":                      {share, change("share", &consolev1.FormChange_Value{Path: "spec.public"})},
		"a text for a number":           {share, change("share", text("spec.copies", "3"))},
		"a number for a text":           {share, change("share", number("spec.title", 3))},
		"a line break":                  {share, change("share", text("spec.title", "a\nb"))},
		"another choice":                {queues, change("new-queue", number("spec.days", 8))},
		"a choice of another type":      {queues, change("new-queue", text("spec.days", "7"))},
		"a whole list in a change":      {share, change("share", emails("spec.viewers", "ann@example.com"))},
		"an address twice":              {queues, change("new-queue", emails("spec.readers", "a@example.com", "a@example.com"))},
		"an entry of a new object":      {queues, with("new-queue", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.readers", "a@example.com") })},
		"an entry of a text":            {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.title", "a@example.com") })},
		"an entry of another field":     {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.owners", "a@example.com") })},
		"an empty entry":                {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = &consolev1.FormChange_AddEntry{} })},
		"an entry and a value": {share, with("share", func(c *consolev1.FormChange) {
			c.EntryChange, c.Values = entry("spec.viewers", "a@example.com"), []*consolev1.FormChange_Value{yes}
		})},
		"a capital letter": {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.viewers", "Ann@example.com") })},
		"no address":       {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.viewers", "ann") })},
		"two addresses":    {share, with("share", func(c *consolev1.FormChange) { c.EntryChange = entry("spec.viewers", "a@example.com b@example.com") })},
	} {
		if err := CheckFormChange(tc.form, tc.c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got := NormalEmail("  Ann@Example.com "); got != "ann@example.com" {
		t.Errorf("NormalEmail: %q", got)
	}
}
