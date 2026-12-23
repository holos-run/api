// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package catalog checks the lists and the forms of a capability: how the
// console shows and changes what a project made with it. The rules are those of
// the Capability kind of api.holos.run, which a broker reads and a console
// does not trust, so both check them here.
package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

const (
	// MaxLists and MaxForms are the most lists and forms of a capability.
	MaxLists = 16
	MaxForms = 16
	// MaxViewBytes is the most bytes of protobuf JSON that the lists and the
	// forms of a capability have together. A broker reports neither when they
	// have more.
	MaxViewBytes = 64 << 10

	maxColumns = 12
	maxFields  = 16
	maxChoices = 32
	maxLabel   = 63
	maxHelp    = 512
	maxPath    = 253
	maxValue   = 253
	maxGroup   = 253
	maxName    = 63
)

var (
	groupName    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)+$`)
	resourceName = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)
	columnPath   = regexp.MustCompile(`^(metadata\.(name|creationTimestamp)|(spec|status)(\.[A-Za-z][A-Za-z0-9_-]*)+)$`)
	linkPath     = regexp.MustCompile(`^(spec|status)(\.[A-Za-z][A-Za-z0-9_-]*)+$`)
	fieldPath    = regexp.MustCompile(`^(metadata\.name|spec(\.[A-Za-z][A-Za-z0-9_-]*)+)$`)
)

// CheckList returns nil when l keeps the rules of Capability.ObjectList.
func CheckList(l *consolev1.Capability_ObjectList) error {
	if err := checkKind(l.GetGroup(), l.GetResource()); err != nil {
		return err
	}
	if n := len(l.GetColumns()); n < 1 || n > maxColumns {
		return fmt.Errorf("%d columns, not 1 to %d", n, maxColumns)
	}
	for i, c := range l.GetColumns() {
		if err := checkColumn(c); err != nil {
			return fmt.Errorf("column %d: %w", i+1, err)
		}
	}
	return nil
}

func checkColumn(c *consolev1.Capability_ObjectList_Column) error {
	if err := checkText("label", c.GetLabel(), 1, maxLabel); err != nil {
		return err
	}
	if err := checkPath("path", c.GetPath(), columnPath); err != nil {
		return err
	}
	if c.GetLinkPath() != "" {
		if err := checkPath("link_path", c.GetLinkPath(), linkPath); err != nil {
			return err
		}
	}
	return checkEnum("format", c.GetFormat(), consolev1.Capability_ObjectList_Format_name)
}

// CheckForm returns nil when f keeps the rules of Capability.Form.
func CheckForm(f *consolev1.Capability_Form) error {
	if id := f.GetFormId(); len(id) > maxName || !resourceName.MatchString(id) {
		return fmt.Errorf("form_id %.80q is not lower-case letters, digits and hyphens that start with a letter", id)
	}
	if err := checkText("title", f.GetTitle(), 1, maxLabel); err != nil {
		return err
	}
	if err := checkKind(f.GetGroup(), f.GetResource()); err != nil {
		return err
	}
	if err := checkEnum("action", f.GetAction(), consolev1.Capability_Form_Action_name); err != nil {
		return err
	}
	if n := len(f.GetFields()); n < 1 || n > maxFields {
		return fmt.Errorf("%d fields, not 1 to %d", n, maxFields)
	}
	names := false
	for i, d := range f.GetFields() {
		if err := checkField(d); err != nil {
			return fmt.Errorf("field %d: %w", i+1, err)
		}
		for _, o := range f.GetFields()[:i] {
			if a, b := d.GetPath()+".", o.GetPath()+"."; strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
				return fmt.Errorf("two fields set %s and %s, which are the same field or one inside the other", o.GetPath(), d.GetPath())
			}
		}
		if d.GetPath() == "metadata.name" {
			if d.GetInput() != consolev1.Capability_Form_INPUT_TEXT {
				return errors.New("the input of metadata.name is not INPUT_TEXT")
			}
			names = true
		}
	}
	if names != (f.GetAction() == consolev1.Capability_Form_ACTION_CREATE) {
		return errors.New("a form that makes an object sets metadata.name, and one that changes an object does not")
	}
	return nil
}

func checkField(d *consolev1.Capability_Form_Field) error {
	if err := checkText("label", d.GetLabel(), 1, maxLabel); err != nil {
		return err
	}
	if err := checkText("help_text", d.GetHelpText(), 0, maxHelp); err != nil {
		return err
	}
	if err := checkEnum("input", d.GetInput(), consolev1.Capability_Form_Input_name); err != nil {
		return err
	}
	if err := checkPath("path", d.GetPath(), fieldPath); err != nil {
		return err
	}
	n := len(d.GetChoices())
	if n > maxChoices || (n > 0) != (d.GetInput() == consolev1.Capability_Form_INPUT_CHOICE) {
		return fmt.Errorf("%d choices: INPUT_CHOICE has 1 to %d, and any other input none", n, maxChoices)
	}
	for _, c := range d.GetChoices() {
		if c.GetValue() == nil {
			return errors.New("a choice has no value")
		}
		if err := checkText("a choice's value", c.GetStringValue(), 0, maxValue); err != nil {
			return err
		}
		if err := checkText("a choice's label", c.GetLabel(), 0, maxLabel); err != nil {
			return err
		}
	}
	return nil
}

// checkKind refuses what cannot be a custom resource. No group of Kubernetes
// or under k8s.io is one, so neither a list nor a form reaches a Secret.
func checkKind(group, resource string) error {
	if len(group) > maxGroup || !groupName.MatchString(group) || group == "k8s.io" || strings.HasSuffix(group, ".k8s.io") {
		return fmt.Errorf("group %.80q is not the group of a custom resource", group)
	}
	if len(resource) > maxName || !resourceName.MatchString(resource) {
		return fmt.Errorf("resource %.80q is not the plural name of a kind", resource)
	}
	return nil
}

func checkPath(what, path string, form *regexp.Regexp) error {
	if len(path) > maxPath || !form.MatchString(path) {
		return fmt.Errorf("%s %.80q does not name one field that is allowed there", what, path)
	}
	return nil
}

func checkText(what, s string, least, most int) error {
	if n := utf8.RuneCountInString(s); n < least || n > most {
		return fmt.Errorf("%s has %d characters, not %d to %d", what, n, least, most)
	}
	return nil
}

func checkEnum[E ~int32](what string, v E, names map[int32]string) error {
	if _, ok := names[int32(v)]; !ok || v == 0 {
		return fmt.Errorf("%s %d is not known", what, int32(v))
	}
	return nil
}

// ViewBytes returns how many bytes of protobuf JSON the lists and the forms
// have together, to compare with MaxViewBytes.
func ViewBytes(lists []*consolev1.Capability_ObjectList, forms []*consolev1.Capability_Form) (int, error) {
	b, err := protojson.Marshal(&consolev1.CapabilityReport_ReportedCapability{Lists: lists, Forms: forms})
	return len(b), err
}
