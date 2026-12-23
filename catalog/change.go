// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

// MaxEmails is the most email addresses of a list in a form that makes an
// object.
const MaxEmails = 100

const maxEmail = 254

// CheckFormChange returns nil when a person may send the change c with the form
// f: it names an object, sets fields of f alone, each once and with a value of
// the type that its input gives, and adds or removes an entry of a list only
// where f changes an object. The console checks it with the form that the broker
// reported, and the broker with the form of the cluster's own Capability. f keeps
// the rules of CheckForm.
//
// Every email address is in lower case, as NormalEmail returns it.
func CheckFormChange(f *consolev1.Capability_Form, c *consolev1.FormChange) error {
	if c.GetFormId() != f.GetFormId() {
		return fmt.Errorf("the change is for the form %.80q, not %s", c.GetFormId(), f.GetFormId())
	}
	if id := c.GetObjectId(); len(id) > maxObjectID || !objectID.MatchString(id) {
		return fmt.Errorf("the name %.80q is not lower-case letters, digits, hyphens and dots", id)
	}
	fields := make(map[string]*consolev1.Capability_Form_Field, len(f.GetFields()))
	for _, d := range f.GetFields() {
		if d.GetPath() != "metadata.name" {
			fields[d.GetPath()] = d
		}
	}
	creates := f.GetAction() == consolev1.Capability_Form_ACTION_CREATE
	if e := entryOf(c); e != nil {
		d := fields[e.GetPath()]
		switch {
		case creates:
			return errors.New("a form that makes an object adds no entry to a list")
		case len(c.GetValues()) > 0:
			return errors.New("a change is one entry of a list, or the values of fields, and not both")
		case d.GetInput() != consolev1.Capability_Form_INPUT_EMAIL_LIST:
			return fmt.Errorf("the form has no list %.80q", e.GetPath())
		}
		return checkEmail(e.GetEmail())
	}
	if len(c.GetValues()) == 0 && !creates {
		return errors.New("the change changes nothing")
	}
	seen := make(map[string]bool, len(c.GetValues()))
	for _, v := range c.GetValues() {
		d := fields[v.GetPath()]
		switch {
		case d == nil:
			return fmt.Errorf("the form has no field %.80q", v.GetPath())
		case seen[v.GetPath()]:
			return fmt.Errorf("the change sets %s twice", v.GetPath())
		}
		seen[v.GetPath()] = true
		if err := checkValue(d, v, creates); err != nil {
			return fmt.Errorf("%s: %w", d.GetLabel(), err)
		}
	}
	return nil
}

func entryOf(c *consolev1.FormChange) *consolev1.FormChange_Entry {
	switch e := c.GetEntryChange().(type) {
	case *consolev1.FormChange_AddEntry:
		if e.AddEntry == nil {
			return &consolev1.FormChange_Entry{}
		}
		return e.AddEntry
	case *consolev1.FormChange_RemoveEntry:
		if e.RemoveEntry == nil {
			return &consolev1.FormChange_Entry{}
		}
		return e.RemoveEntry
	}
	return nil
}

func checkValue(d *consolev1.Capability_Form_Field, v *consolev1.FormChange_Value, creates bool) error {
	switch d.GetInput() {
	case consolev1.Capability_Form_INPUT_TEXT:
		s, ok := v.GetValue().(*consolev1.FormChange_Value_StringValue)
		if !ok {
			return errors.New("the value is not a text")
		}
		if !utf8.ValidString(s.StringValue) || strings.IndexFunc(s.StringValue, unicode.IsControl) >= 0 {
			return errors.New("the text has a character that is not allowed")
		}
		return checkText("the text", s.StringValue, 0, MaxText)
	case consolev1.Capability_Form_INPUT_NUMBER:
		if _, ok := v.GetValue().(*consolev1.FormChange_Value_IntegerValue); !ok {
			return errors.New("the value is not a whole number")
		}
	case consolev1.Capability_Form_INPUT_YES_NO:
		if _, ok := v.GetValue().(*consolev1.FormChange_Value_BoolValue); !ok {
			return errors.New("the value is not yes or no")
		}
	case consolev1.Capability_Form_INPUT_CHOICE:
		for _, c := range d.GetChoices() {
			switch o := c.GetValue().(type) {
			case *consolev1.Capability_Form_Choice_StringValue:
				if s, ok := v.GetValue().(*consolev1.FormChange_Value_StringValue); ok && s.StringValue == o.StringValue {
					return nil
				}
			case *consolev1.Capability_Form_Choice_IntegerValue:
				if n, ok := v.GetValue().(*consolev1.FormChange_Value_IntegerValue); ok && n.IntegerValue == o.IntegerValue {
					return nil
				}
			}
		}
		return errors.New("the value is not one of the choices")
	case consolev1.Capability_Form_INPUT_EMAIL_LIST:
		if !creates {
			return errors.New("an address is added to the list or removed from it, one at a time")
		}
		l, ok := v.GetValue().(*consolev1.FormChange_Value_EmailListValue)
		if !ok {
			return errors.New("the value is not a list of email addresses")
		}
		emails := l.EmailListValue.GetEmails()
		if len(emails) > MaxEmails {
			return fmt.Errorf("%d email addresses, more than %d", len(emails), MaxEmails)
		}
		seen := make(map[string]bool, len(emails))
		for _, e := range emails {
			if err := checkEmail(e); err != nil {
				return err
			}
			if seen[e] {
				return fmt.Errorf("%s is there twice", e)
			}
			seen[e] = true
		}
	default:
		return fmt.Errorf("the input %d is not known", int32(d.GetInput()))
	}
	return nil
}

// NormalEmail returns an email address as a change carries it: in lower case,
// with no space around it.
func NormalEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func checkEmail(e string) error {
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(e) > maxEmail || !utf8.ValidString(e) || e != NormalEmail(e) ||
		strings.IndexFunc(e, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("%.80q is not an email address", e)
	}
	return nil
}
