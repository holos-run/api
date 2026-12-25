// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

const (
	// KeyPrefix is the prefix of the CONFIG bucket key of a record for an
	// object. The full key is
	// `holos.console.delegations.{project}.{api_group}.{kind}.{name}`.
	KeyPrefix = "holos.console.delegations"
	// OwnersKeyPrefix is the prefix of the CONFIG bucket key of a project's
	// owner change. The full key is `holos.console.owners.{project}`.
	OwnersKeyPrefix = "holos.console.owners"
	// PlacementKeyPrefix is the prefix of the CONFIG bucket key of a
	// project's claim or release, a holos.console.v1.PlacementRecord. The
	// full key is `holos.console.placements.{project}`.
	PlacementKeyPrefix = "holos.console.placements"
	// FormChangeKeyPrefix is the prefix of the CONFIG bucket key of a
	// holos.console.v1.FormChangeRecord. The full key is
	// `holos.console.forms.{project}.{digest}`.
	FormChangeKeyPrefix = "holos.console.forms"
	// PlacementReportSubject is the Machine Room submission subject of the
	// broker's holos.console.v1.PlacementReport.
	PlacementReportSubject = "holos.console.broker.placement"
	// ClaimPolicySubject is the Machine Room submission subject of the
	// broker's holos.console.v1.ClaimPolicy.
	ClaimPolicySubject = "holos.console.broker.claimpolicy"
	// CapabilitiesSubject is the Machine Room submission subject of the
	// broker's holos.console.v1.CapabilityReport.
	CapabilitiesSubject = "holos.console.broker.capabilities"
	// GitProjectsSubject is the Machine Room submission subject of the
	// broker's holos.console.v1.GitProjectsReport.
	GitProjectsSubject = "holos.console.broker.gitprojects"
	// ProjectObjectsSubject is the Machine Room submission subject of the
	// broker's holos.console.v1.ProjectObjectsReport.
	ProjectObjectsSubject = "holos.console.broker.objects"
	// CapabilityUsageSubject is the Machine Room submission subject of the
	// broker's holos.console.v1.CapabilityUsageReport.
	CapabilityUsageSubject = "holos.console.broker.usage"
	// EmergencyUpdateKey is the CONFIG bucket key of the
	// holos.console.v1.EmergencyUpdateDirective, in every broker's bucket.
	EmergencyUpdateKey = "holos.console.broker.update"
	// BrokerRenewalKey is the CONFIG bucket key of the
	// holos.console.v1.IdentityRenewalDirective of a broker, in its own
	// bucket.
	BrokerRenewalKey = "holos.console.broker.renewal"
	// AnswerSubject is the Machine Room submission subject of the broker's
	// Answer.
	AnswerSubject = "holos.console.delegation.answer"
)

// AgentRenewalKey is the CONFIG bucket key of the
// holos.console.v1.IdentityRenewalDirective of the agent whose ID, the last
// part of its name, is agentID, in its placement's bucket.
func AgentRenewalKey(agentID string) string {
	return "holos.console.agents." + agentID + ".renewal"
}

// EnvelopeKey returns the CONFIG bucket key of the envelope of a record for
// the object o: `holos.console.delegations.{project}.{api_group}.{kind}.{name}`,
// with every `.` of the API group and the name written as `_`. Neither may
// hold a `_`, so the key reads back with ParseEnvelopeKey. The placement is
// not part of the key: the bucket is the cluster's broker's. One key per
// object makes one live record per object.
func EnvelopeKey(o ObjectRef) (string, error) {
	if err := o.Validate(); err != nil {
		return "", err
	}
	return strings.Join([]string{
		KeyPrefix,
		o.Project,
		strings.ReplaceAll(o.APIGroup, ".", "_"),
		o.Kind,
		strings.ReplaceAll(o.Name, ".", "_"),
	}, "."), nil
}

// ParseEnvelopeKey parses a key that EnvelopeKey made. The ObjectRef it
// returns has no placement.
func ParseEnvelopeKey(key string) (ObjectRef, error) {
	rest, ok := strings.CutPrefix(key, KeyPrefix+".")
	if !ok {
		return ObjectRef{}, fmt.Errorf("key %q does not start with %s", key, KeyPrefix)
	}
	parts := strings.Split(rest, ".")
	if len(parts) != 4 {
		return ObjectRef{}, fmt.Errorf("key %q does not have 4 tokens after %s", key, KeyPrefix)
	}
	o := ObjectRef{
		Project:  parts[0],
		APIGroup: strings.ReplaceAll(parts[1], "_", "."),
		Kind:     parts[2],
		Name:     strings.ReplaceAll(parts[3], "_", "."),
	}
	// Check every part but the placement, which the key does not hold.
	check := o
	check.Placement = o.Project
	if err := check.Validate(); err != nil {
		return ObjectRef{}, fmt.Errorf("key %q: %w", key, err)
	}
	return o, nil
}

// OwnersKey returns the CONFIG bucket key of a project's owner change,
// `holos.console.owners.{project}`.
func OwnersKey(project string) (string, error) {
	if err := ValidID(project); err != nil {
		return "", err
	}
	return OwnersKeyPrefix + "." + project, nil
}

// PlacementKey returns the CONFIG bucket key of a project's claim or
// release, `holos.console.placements.{project}`. A release replaces the
// claim at the same key, and a claim again replaces the release.
func PlacementKey(project string) (string, error) {
	if err := ValidID(project); err != nil {
		return "", err
	}
	return PlacementKeyPrefix + "." + project, nil
}

// FormChangeKey returns the CONFIG bucket key of a change that a person filled
// in in a form, for the object o: `holos.console.forms.{project}.{digest}`. The
// digest is of what the change is about: the object, and the capability and the
// form, or for one entry of a list, whether it is added or removed and by
// whichever form, the list and the entry. So a newer change of the same thing
// has the same key, and the changes of two entries of one list have two.
func FormChangeKey(o ObjectRef, change *consolev1.FormChange) (string, error) {
	if err := o.ValidateFormObject(); err != nil {
		return "", err
	}
	parts := []string{o.APIGroup, o.Kind, o.Name}
	if e := cmp.Or(change.GetAddEntry(), change.GetRemoveEntry()); e != nil {
		parts = append(parts, "entry", e.GetPath(), e.GetEmail())
	} else {
		parts = append(parts, "form", change.GetCapabilityId(), change.GetFormId())
	}
	return digestKey(o.Project, parts)
}

// ObjectDeletionKey returns the CONFIG bucket key of the record that deletes the
// object o: `holos.console.forms.{project}.{digest}`, with a digest that no form
// change of the object has. So a deletion takes the place of no change, and no
// change takes its place.
func ObjectDeletionKey(o ObjectRef) (string, error) {
	if err := o.ValidateFormObject(); err != nil {
		return "", err
	}
	return digestKey(o.Project, []string{o.APIGroup, o.Kind, o.Name, "delete"})
}

func digestKey(project string, parts []string) (string, error) {
	b, err := json.Marshal(parts)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return FormChangeKeyPrefix + "." + project + "." + hex.EncodeToString(sum[:16]), nil
}

// Key returns the CONFIG bucket key of the record: OwnersKey for an owner
// change, PlacementKey for a claim or a release, ObjectDeletionKey for an object
// delete, and EnvelopeKey for any other purpose but a form write, whose key FormChangeKey makes from the change
// too.
func (c Claims) Key() (string, error) {
	switch c.Purpose {
	case PurposeOwnerChange:
		return OwnersKey(c.Project)
	case PurposeClaim, PurposeRelease:
		return PlacementKey(c.Project)
	case PurposeFormWrite:
		return "", fmt.Errorf("%w: the key of a %s record needs the change", ErrPurposeMismatch, c.Purpose)
	case PurposeObjectDelete:
		return ObjectDeletionKey(c.ObjectRef)
	}
	return EnvelopeKey(c.ObjectRef)
}

// MatchesObject reports whether an object, by its API group, kind,
// namespace and name, is the record's object. The namespace must be the
// record's project. An owner change, a claim and a release match no
// object. The error wraps ErrObjectMismatch.
func (c Claims) MatchesObject(apiGroup, kind, namespace, name string) error {
	if !c.Purpose.namesObject() {
		return fmt.Errorf("%w: a %s record names no object", ErrObjectMismatch, c.Purpose)
	}
	got := ObjectRef{Project: namespace, Placement: c.Placement, APIGroup: apiGroup, Kind: kind, Name: name}
	if got != c.ObjectRef {
		return fmt.Errorf("%w: object %s/%s %s/%s, record %s/%s %s/%s", ErrObjectMismatch,
			apiGroup, kind, namespace, name, c.APIGroup, c.Kind, c.Project, c.Name)
	}
	return nil
}

// CheckEnvelope checks that an envelope's instance fits its record's
// purpose, and returns the purpose. An envelope at an object's key is a
// contract write or a first write when it carries an instance, and a
// contract delete when it carries none (instance nil or empty). A write's
// instance must be the record's object, as MatchesInstance checks. A
// delete that carries an instance, a write that carries none, or an owner
// change that carries one wraps ErrPurposeMismatch. A claim or a release
// travels in a holos.console.v1.PlacementRecord, never in an Envelope, so
// either wraps ErrPurposeMismatch too.
func CheckEnvelope(c Claims, instance map[string]any) error {
	has := len(instance) > 0
	switch c.Purpose {
	case PurposeContractWrite, PurposeFirstWrite:
		if !has {
			return fmt.Errorf("%w: a %s envelope carries no instance", ErrPurposeMismatch, c.Purpose)
		}
		return c.MatchesInstance(instance)
	case PurposeContractDelete, PurposeOwnerChange:
		if has {
			return fmt.Errorf("%w: a %s envelope carries an instance", ErrPurposeMismatch, c.Purpose)
		}
		return nil
	case PurposeClaim, PurposeRelease:
		return fmt.Errorf("%w: a %s record travels in a placement record, not an envelope", ErrPurposeMismatch, c.Purpose)
	case PurposeFormWrite, PurposeObjectDelete:
		return fmt.Errorf("%w: a %s record travels in a form change record, not an envelope", ErrPurposeMismatch, c.Purpose)
	}
	return fmt.Errorf("%w: purpose %q is not known", ErrInvalidRecord, c.Purpose)
}

// MatchesInstance reports whether a Kubernetes object, as a JSON object
// decoded into a map, such as google.protobuf.Struct's AsMap gives, is the
// record's object. It reads apiVersion, kind, metadata.namespace and
// metadata.name. The namespace must be set. The error wraps
// ErrObjectMismatch.
func (c Claims) MatchesInstance(obj map[string]any) error {
	apiVersion, _ := obj["apiVersion"].(string)
	kind, _ := obj["kind"].(string)
	meta, _ := obj["metadata"].(map[string]any)
	namespace, _ := meta["namespace"].(string)
	name, _ := meta["name"].(string)
	group, _, ok := strings.Cut(apiVersion, "/")
	if !ok {
		// A core group apiVersion, such as v1, has no group.
		group = ""
	}
	return c.MatchesObject(group, kind, namespace, name)
}
