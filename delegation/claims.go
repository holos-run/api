// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package delegation is the delegation record: the one record that travels
// from the Holos Console to a cluster and says who asked. It names the
// person, the cluster and the project, the single object the request is
// for, and how long it may be believed.
//
// The record is a JWT. The console signs it with Sign, and the cluster side,
// the holos-authenticator's client and the broker, checks it with Verify,
// so both compute the same bytes. Claims documents each claim, and the
// proto message holos.console.delegation.v1.Claims documents the same
// contract. The package has no Kubernetes dependency: an instance is a plain
// JSON object, as MatchesInstance reads it.
package delegation

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The names of the JWT claims of a record. Every claim of the object, and
// the purpose, is a top-level string claim, so that the holos-authenticator
// can map each to an Impersonate-Extra header for an admission policy.
const (
	ClaimIssuer           = "iss"
	ClaimAudience         = "aud"
	ClaimSubject          = "sub"
	ClaimEmail            = "email"
	ClaimEmailVerified    = "email_verified"
	ClaimGroups           = "groups"
	ClaimPurpose          = "holos_purpose"
	ClaimProject          = "holos_project"
	ClaimPlacement        = "holos_placement"
	ClaimAPIGroup         = "holos_api_group"
	ClaimKind             = "holos_kind"
	ClaimName             = "holos_name"
	ClaimRequestID        = "holos_request_id"
	ClaimJWTID            = "jti"
	ClaimIssuedAt         = "iat"
	ClaimExpiry           = "exp"
	ClaimOwners           = "holos_owners"
	ClaimOwnersGeneration = "holos_owners_generation"
	ClaimEditors          = "holos_editors"
	ClaimViewers          = "holos_viewers"
	// ClaimDisplayName and ClaimDescription are the project's name and
	// description, in an owner change.
	ClaimDisplayName = "holos_display_name"
	ClaimDescription = "holos_description"
	// ClaimEnabledCapabilities lists the capabilities that owners of the
	// project enabled, in an owner change.
	ClaimEnabledCapabilities = "holos_enabled_capabilities"
	// ClaimHostApprovals lists the hosts outside the cluster that owners of
	// the project approved, each for one app or agent, in an owner change.
	ClaimHostApprovals = "holos_host_approvals"
	// ClaimLimits lists the limits that owners of the project raised, in an
	// owner change.
	ClaimLimits = "holos_limits"
	// ClaimStops lists what people of the project and the platform team stopped,
	// and ClaimStopLifts the stops they lifted, in an owner change.
	ClaimStops     = "holos_stops"
	ClaimStopLifts = "holos_stop_lifts"
	// ClaimModelShares lists the shares of the project's model budget that its
	// owners set, each for one app or agent, in an owner change.
	ClaimModelShares = "holos_model_shares"
	// ClaimPathApprovals lists the paths of the project's apps that its owners
	// opened to programs, in an owner change.
	ClaimPathApprovals = "holos_path_approvals"
	// ClaimAccessApprovals lists the apps of other projects and the blocks of
	// addresses that the project's owners let in, in an owner change.
	ClaimAccessApprovals = "holos_access_approvals"
	// ClaimPlacementGeneration is the counter of a claim or a release.
	ClaimPlacementGeneration = "holos_placement_generation"
	// ClaimAdopt marks a claim whose namespace the broker may adopt.
	ClaimAdopt = "holos_adopt"
)

const (
	// Lifetime is how long a record may be believed: exp is exactly iat
	// plus Lifetime.
	Lifetime = 10 * time.Minute
	// ResignPeriod is how often the console signs a fresh record while a
	// request stands, well inside Lifetime.
	ResignPeriod = 3 * time.Minute
	// ClockSkew is how far in the future a record's iat may be, by the
	// verifier's clock. exp has no leeway.
	ClockSkew = time.Minute
	// MinHold is the shortest hold a claim policy may set before a
	// released namespace is deleted. It is longer than Lifetime plus
	// ClockSkew, so no claim signed before a release is still valid when
	// the broker deletes the root.
	MinHold = time.Hour
	// Tombstone is how long, at least, a broker keeps a placement's
	// counter after it deletes the root: Lifetime plus ClockSkew, so a
	// claim signed before the release cannot make the root again from a
	// counter of 0.
	Tombstone = Lifetime + ClockSkew
	// MaxDisplayName and MaxDescription are the most characters of a
	// project's name and description.
	MaxDisplayName = 63
	MaxDescription = 500
	// MaxEnabledCapabilities is the most capabilities an owner change may
	// name, the most that a broker reports of a cluster.
	MaxEnabledCapabilities = 200
	// MaxHostApprovals is the most hosts an owner change may approve, and
	// MaxHostApprovalsSize the most bytes that they may have together, each as
	// HostApproval.String, joined with commas. A cluster keeps them in one
	// annotation of the project's namespace, and the bucket that brings the
	// records of all its projects holds 1 MiB.
	MaxHostApprovals     = 100
	MaxHostApprovalsSize = 16 << 10
	// MaxLimitRaises is the most limits an owner change may raise.
	MaxLimitRaises = 32
	// MaxStops is the most stops of apps that a project has on a cluster for each
	// StopAuthority, MaxStopLifts the most lifts in an owner change, which is as
	// many as there can be stops, those of the whole project too, and
	// MaxStopReason the most characters of a Stop's Reason. A cluster keeps the
	// stops in one annotation of the project's namespace.
	MaxStops      = 50
	MaxStopLifts  = 2*MaxStops + 2
	MaxStopReason = 200
	// MaxModelShares is the most shares of its model budget that a project has on a
	// cluster, which keeps them in one annotation of the project's namespace, and
	// MaxModelShareCents the largest share: the most that a cluster counts in a day.
	MaxModelShares     = 50
	MaxModelShareCents = 40_000_00
	// MaxPathApprovals is the most paths that an owner change may open, and
	// MaxPathApprovalsSize the most bytes that they may have together, each as
	// PathApproval.String, joined with commas, which keeps them in one annotation of
	// the project's namespace. MaxPathSubjects is the most subjects of one.
	MaxPathApprovals     = 100
	MaxPathApprovalsSize = 16 << 10
	MaxPathSubjects      = 10
	// MaxAccessApprovals is the most openings that an owner change may have, and
	// MaxAccessApprovalsSize the most bytes that they may have together, each as
	// AccessApproval.String, joined with commas, which keeps them in one annotation of
	// the project's namespace. MaxAccessPaths is the most paths of one.
	MaxAccessApprovals     = 100
	MaxAccessApprovalsSize = 16 << 10
	MaxAccessPaths         = 10
)

// Purpose says what a record may be used for. It is the claim
// holos_purpose.
type Purpose string

const (
	// PurposeContractWrite: an owner of the project writes one contract
	// instance. Its one group is the project's owner group.
	PurposeContractWrite Purpose = "contract-write"
	// PurposeFirstWrite: the first write of a project on a cluster. Its one
	// group is ClaimersGroup.
	PurposeFirstWrite Purpose = "first-write"
	// PurposeOwnerChange: the project's full lists of owners, editors and
	// viewers, with one counter that only grows. It names no object and carries no group.
	PurposeOwnerChange Purpose = "owner-change"
	// PurposeContractDelete: an owner of the project deletes one contract
	// instance. Its one group is the project's owner group.
	PurposeContractDelete Purpose = "contract-delete"
	// PurposeClaim: a person claimed the project on the cluster, with a
	// placement counter that only grows. It names no object and carries no
	// group.
	PurposeClaim Purpose = "claim"
	// PurposeRelease: a person released the project from the cluster, with
	// the next placement counter. It names no object and carries no group.
	PurposeRelease Purpose = "release"
	// PurposeFormWrite: an owner or an editor of the project filled in a form of
	// a capability, for one object. Its one group is the group of the person's
	// role, and the object's Kind is the plural name of the kind, as the form
	// names it.
	PurposeFormWrite Purpose = "form-write"
	// PurposeObjectDelete: an owner or an editor of the project deletes one
	// object that the project made with a capability. Its group and its object
	// are as those of a form write.
	PurposeObjectDelete Purpose = "object-delete"
)

// Purposes lists every purpose.
var Purposes = []Purpose{PurposeContractWrite, PurposeFirstWrite, PurposeOwnerChange, PurposeContractDelete, PurposeClaim, PurposeRelease, PurposeFormWrite, PurposeObjectDelete}

// namesObject reports whether a record of the purpose names one object and
// carries one group. An owner change, a claim and a release name only the
// project and the placement.
func (p Purpose) namesObject() bool {
	return p == PurposeContractWrite || p == PurposeFirstWrite || p == PurposeContractDelete || p == PurposeFormWrite || p == PurposeObjectDelete
}

// Valid reports whether p is one of Purposes.
func (p Purpose) Valid() bool { return slices.Contains(Purposes, p) }

// Role is a person's role on a project, as a group names it.
type Role string

const (
	// RoleOwner is an owner of the project, direct or inherited.
	RoleOwner Role = "owner"
	// RoleEditor may change what is in the project, and not its members. Only
	// a form write and an object delete carry the editor group, and no record the
	// viewer group.
	RoleEditor Role = "editor"
	// RoleViewer may see what is in the project, and change nothing.
	RoleViewer Role = "viewer"
)

// Roles lists every role, highest first.
var Roles = []Role{RoleOwner, RoleEditor, RoleViewer}

// Valid reports whether r is one of Roles.
func (r Role) Valid() bool { return slices.Contains(Roles, r) }

// Groups.
const (
	// ProjectGroupFormat is the format of a project role's group, with the
	// project and the role.
	ProjectGroupFormat = "/projects/%s/roles/%s"
	// ClaimersGroup is the one group of a first write. It has two path
	// segments where a project role's group has four, so it never parses
	// as one.
	ClaimersGroup = "/projects/claimers"
)

// ProjectGroup returns the group of a role on a project, such as
// `/projects/checkout/roles/owner`.
func ProjectGroup(project string, role Role) string {
	return fmt.Sprintf(ProjectGroupFormat, project, role)
}

// OwnerGroup returns the owner group of a project,
// `/projects/{project}/roles/owner`.
func OwnerGroup(project string) string { return ProjectGroup(project, RoleOwner) }

// ParseProjectGroup parses a project role's group. ok is false for any
// other string, ClaimersGroup included, and for a project that breaks the
// ID rule or a role that is not known. It parses the group of every role, so
// a caller that asks for an owner must check the role.
func ParseProjectGroup(group string) (project string, role Role, ok bool) {
	parts := strings.Split(group, "/")
	if len(parts) != 5 || parts[0] != "" || parts[1] != "projects" || parts[3] != "roles" {
		return "", "", false
	}
	if ValidID(parts[2]) != nil || !Role(parts[4]).Valid() {
		return "", "", false
	}
	return parts[2], Role(parts[4]), true
}

// The errors that Validate, Verify and MatchesInstance wrap. Each maps to an
// Answer reason with Reason.
var (
	ErrInvalidRecord   = errors.New("invalid delegation record")
	ErrExpired         = errors.New("delegation record expired")
	ErrBadSignature    = errors.New("delegation record signature does not verify")
	ErrWrongIssuer     = errors.New("delegation record has the wrong issuer")
	ErrWrongAudience   = errors.New("delegation record has the wrong audience")
	ErrPurposeMismatch = errors.New("delegation record has another purpose")
	ErrObjectMismatch  = errors.New("object does not match the delegation record")
	ErrCounterStale    = errors.New("record is older than the one held")
)

// ObjectRef names the single object a record is for: one Kubernetes object
// in a project's namespace on one cluster. Its namespace is the project.
type ObjectRef struct {
	// Project is the project's ID and the object's namespace. Claim
	// holos_project.
	Project string `json:"holos_project"`
	// Placement is the placement's ID, the cluster's ID. Claim
	// holos_placement.
	Placement string `json:"holos_placement"`
	// APIGroup is the object's API group, without its version. Empty in an
	// owner change. Claim holos_api_group.
	APIGroup string `json:"holos_api_group,omitempty"`
	// Kind is the object's kind, and in a form write the plural name of its
	// kind. Empty in an owner change. Claim holos_kind.
	Kind string `json:"holos_kind,omitempty"`
	// Name is the object's name. Empty in an owner change. Claim
	// holos_name.
	Name string `json:"holos_name,omitempty"`
}

// Claims are the claims of a record. Its JSON is the JWT's payload, field
// for field and in this order. The fields of the embedded ObjectRef are
// top-level claims.
type Claims struct {
	// Issuer is the console's issuer URL, matched byte for byte.
	Issuer string `json:"iss"`
	// Audience is the cluster identifier the console issues and the
	// platform team sets in site values. One string, never a list.
	Audience string `json:"aud"`
	// Subject is the person's WorkOS user id. Empty in an owner change
	// that names no person.
	Subject string `json:"sub"`
	// Email is the person's email address, in lower case. Empty in an
	// owner change that names no person.
	Email string `json:"email"`
	// EmailVerified is true, but in an owner change that names no person,
	// where it is false.
	EmailVerified bool `json:"email_verified"`
	// Groups holds exactly one group, except in an owner change, which
	// holds none.
	Groups []string `json:"groups,omitempty"`
	// Purpose is what the record may be used for.
	Purpose Purpose `json:"holos_purpose"`
	ObjectRef
	// RequestID is a UUID the console picks for the request. It equals ID.
	RequestID string `json:"holos_request_id"`
	// ID is the JWT's ID, the request ID.
	ID string `json:"jti"`
	// IssuedAt is when the console signed the record, in seconds since the
	// epoch.
	IssuedAt int64 `json:"iat"`
	// Expiry is IssuedAt plus Lifetime, in seconds since the epoch.
	Expiry int64 `json:"exp"`
	// Owners is, in an owner change only, every owner's email address,
	// lower case, sorted and without repeats.
	Owners []string `json:"holos_owners,omitempty"`
	// OwnersGeneration is, in an owner change only, a counter of 1 or more
	// that only grows, with each change of the owners, editors, viewers,
	// name, description, enabled capabilities or host approvals.
	OwnersGeneration int64 `json:"holos_owners_generation,omitempty"`
	// PlacementGeneration is, in a claim or a release only, a counter of 1
	// or more that only grows. A claim and a release of one placement share
	// it.
	PlacementGeneration int64 `json:"holos_placement_generation,omitempty"`
	// Adopt is, in a claim only, true when an owner confirmed that the
	// project's placement is handed to the broker with the namespace it
	// has: the broker may adopt a namespace of the project's name that a
	// person made, when it holds the adoption marker. Absent when false.
	Adopt bool `json:"holos_adopt,omitempty"`
	// Editors and Viewers are, in an owner change only, every editor's and
	// every viewer's email address, in the form of Owners. An address is in
	// one of the three lists alone. A verifier from before the claims
	// refuses a record that carries one, so an empty list is absent.
	Editors []string `json:"holos_editors,omitempty"`
	Viewers []string `json:"holos_viewers,omitempty"`
	// DisplayName and Description are, in an owner change only, the
	// project's name and what it is for, as its owners write them, under the
	// counter OwnersGeneration. A verifier from before the claims refuses a
	// record that carries one, so an empty one is absent.
	DisplayName string `json:"holos_display_name,omitempty"`
	Description string `json:"holos_description,omitempty"`
	// EnabledCapabilities is, in an owner change only, the ID of each
	// capability that an owner of the project enabled on the cluster, sorted
	// and without repeats, under the counter OwnersGeneration. It is the
	// whole list, so an absent one is empty. A verifier from before the claim
	// refuses a record that carries one.
	EnabledCapabilities []string `json:"holos_enabled_capabilities,omitempty"`
	// HostApprovals are, in an owner change only, the hosts outside the
	// cluster that an owner of the project approved there, each for one app or
	// agent, sorted by HostApproval.String and without repeats, under the
	// counter OwnersGeneration. It is the whole list, so an absent one is empty.
	// A verifier from before the claim refuses a record that carries one.
	HostApprovals []HostApproval `json:"holos_host_approvals,omitempty"`
	// Limits are, in an owner change only, the limits that an owner of the
	// project raised on the cluster, sorted by figure and without repeats, under
	// the counter OwnersGeneration. It is the whole list, so an absent one is
	// empty. A verifier from before the claim refuses a record that carries one.
	Limits []LimitRaise `json:"holos_limits,omitempty"`
	// Stops are, in an owner change only, what an owner of the project or the
	// platform team stopped on the cluster, and StopLifts the stops that one of
	// them lifted, each sorted by StopTarget.String and without repeats, under
	// the counter OwnersGeneration. Neither is the whole list: a stop that is in
	// neither holds as it is on the cluster, so nothing starts again because a
	// record left it out. A verifier from before the claims refuses a record
	// that carries one.
	Stops     []Stop     `json:"holos_stops,omitempty"`
	StopLifts []StopLift `json:"holos_stop_lifts,omitempty"`
	// ModelShares are, in an owner change only, the shares of the project's model
	// budget that an owner of the project set on the cluster, each for one app or
	// agent, sorted by ModelShare.Key and without repeats, under the counter
	// OwnersGeneration. It is the whole list, so an absent one is empty. A verifier
	// from before the claim refuses a record that carries one.
	ModelShares []ModelShare `json:"holos_model_shares,omitempty"`
	// PathApprovals are, in an owner change only, the paths of the project's apps on
	// the cluster that an owner of the project opened to programs, sorted by
	// PathApproval.String and without repeats, under the counter OwnersGeneration. It
	// is the whole list, so an absent one is empty. A verifier from before the claim
	// refuses a record that carries one.
	PathApprovals []PathApproval `json:"holos_path_approvals,omitempty"`
	// AccessApprovals are, in an owner change only, the apps of other projects and the
	// blocks of addresses that an owner of the project let in on the cluster, sorted by
	// AccessApproval.String and without repeats, under the counter OwnersGeneration. It
	// is the whole list, so an absent one is empty. A verifier from before the claim
	// refuses a record that carries one.
	AccessApprovals []AccessApproval `json:"holos_access_approvals,omitempty"`
}

// Members are the people of a project by role, each by email address in
// lower case, in one list alone.
type Members struct {
	Owners, Editors, Viewers []string
}

// SortMembers returns m with each list in lower case, sorted and without
// repeats, and each address in the list of its highest role alone, as an
// owner change carries them.
func SortMembers(m Members) Members {
	out := Members{Owners: SortOwners(m.Owners)}
	held := func(e string) bool { return slices.Contains(out.Owners, e) || slices.Contains(out.Editors, e) }
	out.Editors = slices.DeleteFunc(SortOwners(m.Editors), held)
	out.Viewers = slices.DeleteFunc(SortOwners(m.Viewers), held)
	return out
}

// Equal reports whether m and o hold the same people in the same roles, in
// any order. A nil list equals an empty one.
func (m Members) Equal(o Members) bool {
	return slices.Equal(SortOwners(m.Owners), SortOwners(o.Owners)) &&
		slices.Equal(SortOwners(m.Editors), SortOwners(o.Editors)) &&
		slices.Equal(SortOwners(m.Viewers), SortOwners(o.Viewers))
}

// Members returns the people an owner change lists.
func (c Claims) Members() Members {
	return Members{Owners: c.Owners, Editors: c.Editors, Viewers: c.Viewers}
}

// SetIssueTime sets IssuedAt to t, in whole seconds, and Expiry to
// Lifetime later.
func (c *Claims) SetIssueTime(t time.Time) {
	c.IssuedAt = t.Unix()
	c.Expiry = t.Add(Lifetime).Unix()
}

// SetRequestID sets both RequestID and ID, the JWT's ID.
func (c *Claims) SetRequestID(id string) {
	c.RequestID = id
	c.ID = id
}

// IssueTime returns IssuedAt as a time.
func (c Claims) IssueTime() time.Time { return time.Unix(c.IssuedAt, 0) }

// ExpireTime returns Expiry as a time.
func (c Claims) ExpireTime() time.Time { return time.Unix(c.Expiry, 0) }

var (
	idPattern       = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	subjectPattern  = regexp.MustCompile(`^user_[0-9A-Za-z]+$`)
	uuid4Pattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	kindPattern     = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)
	resourcePattern = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	dnsLabel        = `[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?`
	apiGroupPattern = regexp.MustCompile(`^` + dnsLabel + `(\.` + dnsLabel + `)+$`)
	// capabilityPattern is the name of a Capability object.
	capabilityPattern = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	namePattern       = regexp.MustCompile(`^` + dnsLabel + `(\.` + dnsLabel + `)*$`)
)

// ValidID reports whether id follows the rule of a project ID and a
// cluster ID: it matches `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, is 2 to 54
// characters long and does not start with `kube-` or `project-`.
func ValidID(id string) error {
	switch {
	case len(id) < 2 || len(id) > 54:
		return fmt.Errorf("%q is not 2 to 54 characters long", id)
	case !idPattern.MatchString(id):
		return fmt.Errorf("%q does not match %s", id, idPattern)
	case strings.HasPrefix(id, "kube-"), strings.HasPrefix(id, "project-"):
		return fmt.Errorf("%q starts with a reserved prefix", id)
	}
	return nil
}

// ValidRequestID reports whether id is a UUID version 4 in lower case.
func ValidRequestID(id string) error {
	if !uuid4Pattern.MatchString(id) {
		return fmt.Errorf("%q is not a lowercase UUID version 4", id)
	}
	return nil
}

// ValidCapabilityID reports whether id can be the ID of a capability, the name
// of its object: a DNS label that starts with a letter.
func ValidCapabilityID(id string) error {
	if !capabilityPattern.MatchString(id) {
		return fmt.Errorf("%q does not match %s", id, capabilityPattern)
	}
	return nil
}

// ValidEnabledCapabilities checks the list of an owner change: at most
// MaxEnabledCapabilities IDs, sorted and without repeats.
func ValidEnabledCapabilities(ids []string) error {
	if len(ids) > MaxEnabledCapabilities {
		return fmt.Errorf("%d enabled capabilities, more than %d", len(ids), MaxEnabledCapabilities)
	}
	for i, id := range ids {
		if err := ValidCapabilityID(id); err != nil {
			return fmt.Errorf("enabled capability: %w", err)
		}
		if i > 0 && ids[i-1] >= id {
			return errors.New("enabled capabilities are not sorted without repeats")
		}
	}
	return nil
}

func validEmail(email string) error {
	if email == "" {
		return errors.New("email is empty")
	}
	if email != strings.ToLower(email) {
		return fmt.Errorf("email %q is not lower case", email)
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(email) > 254 {
		return fmt.Errorf("email %q is not an email address", email)
	}
	if strings.IndexFunc(email, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("email %q holds a space or control character", email)
	}
	return nil
}

func validToken(field, v string) error {
	if v == "" {
		return fmt.Errorf("%s is empty", field)
	}
	if strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("%s %q holds a space or control character", field, v)
	}
	return nil
}

// Validate checks that the object names one object: the project and
// placement follow the ID rule, the API group is a DNS subdomain with a
// dot, the kind is a Kubernetes kind and the name a DNS subdomain. The object
// of a form write or an object delete is not one: ValidateFormObject checks it.
func (o ObjectRef) Validate() error {
	if err := o.validateNames(); err != nil {
		return err
	}
	if !kindPattern.MatchString(o.Kind) {
		return fmt.Errorf("kind %q is not a Kubernetes kind", o.Kind)
	}
	return nil
}

// ValidateFormObject checks the object of a form write or an object delete, as Validate does, but
// that its Kind is the plural name of a kind, such as staticsites.
func (o ObjectRef) ValidateFormObject() error {
	if err := o.validateNames(); err != nil {
		return err
	}
	if !resourcePattern.MatchString(o.Kind) {
		return fmt.Errorf("kind %q is not the plural name of a kind", o.Kind)
	}
	return nil
}

func (o ObjectRef) validateNames() error {
	if err := ValidID(o.Project); err != nil {
		return fmt.Errorf("project: %w", err)
	}
	if err := ValidID(o.Placement); err != nil {
		return fmt.Errorf("placement: %w", err)
	}
	if len(o.APIGroup) > 253 || !apiGroupPattern.MatchString(o.APIGroup) {
		return fmt.Errorf("api group %q is not a DNS subdomain with a dot", o.APIGroup)
	}
	if len(o.Name) > 253 || !namePattern.MatchString(o.Name) {
		return fmt.Errorf("name %q is not a DNS subdomain", o.Name)
	}
	return nil
}

// ValidateShape checks that the claims have the one shape of their
// purpose, without looking at the clock. Sign refuses claims that fail it.
// The error wraps ErrInvalidRecord.
func (c Claims) ValidateShape() error {
	if err := c.validateShape(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidRecord, err)
	}
	return nil
}

func (c Claims) validateShape() error {
	if err := validToken("issuer", c.Issuer); err != nil {
		return err
	}
	if err := validToken("audience", c.Audience); err != nil {
		return err
	}
	if !c.Purpose.Valid() {
		return fmt.Errorf("purpose %q is not known", c.Purpose)
	}
	// An owner change may name no person: a removal, or an owner of the
	// organization who left it, has nobody behind it. One that names a
	// person names them as every other record does.
	if c.Purpose != PurposeOwnerChange || c.Subject != "" || c.Email != "" || c.EmailVerified {
		if !subjectPattern.MatchString(c.Subject) {
			return fmt.Errorf("subject %q is not a WorkOS user id", c.Subject)
		}
		if err := validEmail(c.Email); err != nil {
			return err
		}
		if !c.EmailVerified {
			return errors.New("email is not verified")
		}
	}
	if err := ValidRequestID(c.RequestID); err != nil {
		return fmt.Errorf("request id: %w", err)
	}
	if c.ID != c.RequestID {
		return fmt.Errorf("jti %q is not the request id %q", c.ID, c.RequestID)
	}
	if c.IssuedAt <= 0 {
		return errors.New("iat is not set")
	}
	if c.Expiry-c.IssuedAt != int64(Lifetime/time.Second) {
		return fmt.Errorf("exp is %ds after iat, not %ds", c.Expiry-c.IssuedAt, int64(Lifetime/time.Second))
	}

	if !c.Purpose.namesObject() {
		if err := c.validateProjectOnly(); err != nil {
			return err
		}
		if c.Purpose == PurposeOwnerChange {
			return c.validateOwnerChange()
		}
		return c.validatePlacementChange()
	}

	validate, want := c.ObjectRef.Validate, []string{OwnerGroup(c.Project)}
	switch c.Purpose {
	case PurposeFirstWrite:
		want = []string{ClaimersGroup}
	case PurposeFormWrite, PurposeObjectDelete:
		validate = c.ObjectRef.ValidateFormObject
		want = append(want, ProjectGroup(c.Project, RoleEditor))
	}
	if err := validate(); err != nil {
		return err
	}
	if len(c.Groups) != 1 || !slices.Contains(want, c.Groups[0]) {
		return fmt.Errorf("groups %q: a %s record holds exactly one of %q", c.Groups, c.Purpose, want)
	}
	if err := c.validateNoMembers(); err != nil {
		return err
	}
	if c.PlacementGeneration != 0 {
		return fmt.Errorf("a %s record carries no placement generation", c.Purpose)
	}
	if c.Adopt {
		return fmt.Errorf("a %s record adopts no namespace", c.Purpose)
	}
	return nil
}

// validateProjectOnly checks a record that names only the project and the
// placement: an owner change, a claim or a release.
func (c Claims) validateProjectOnly() error {
	if err := ValidID(c.Project); err != nil {
		return fmt.Errorf("project: %w", err)
	}
	if err := ValidID(c.Placement); err != nil {
		return fmt.Errorf("placement: %w", err)
	}
	if c.APIGroup != "" || c.Kind != "" || c.Name != "" {
		return fmt.Errorf("a %s record names no object", c.Purpose)
	}
	if len(c.Groups) != 0 {
		return fmt.Errorf("groups %q: a %s record holds none", c.Groups, c.Purpose)
	}
	return nil
}

// validateNoMembers checks a record that is not an owner change, which
// lists nobody.
func (c Claims) validateNoMembers() error {
	if len(c.Owners) != 0 || c.OwnersGeneration != 0 {
		return fmt.Errorf("a %s record carries no owners", c.Purpose)
	}
	if len(c.Editors) != 0 || len(c.Viewers) != 0 {
		return fmt.Errorf("a %s record carries no editors or viewers", c.Purpose)
	}
	if c.DisplayName != "" || c.Description != "" {
		return fmt.Errorf("a %s record carries no name or description of the project", c.Purpose)
	}
	if len(c.EnabledCapabilities) != 0 {
		return fmt.Errorf("a %s record enables no capability", c.Purpose)
	}
	if len(c.HostApprovals) != 0 {
		return fmt.Errorf("a %s record approves no host", c.Purpose)
	}
	if len(c.Limits) != 0 {
		return fmt.Errorf("a %s record raises no limit", c.Purpose)
	}
	if len(c.Stops) != 0 || len(c.StopLifts) != 0 {
		return fmt.Errorf("a %s record stops nothing and lifts no stop", c.Purpose)
	}
	if len(c.ModelShares) != 0 {
		return fmt.Errorf("a %s record sets no share of a model budget", c.Purpose)
	}
	if len(c.PathApprovals) != 0 {
		return fmt.Errorf("a %s record opens no path", c.Purpose)
	}
	if len(c.AccessApprovals) != 0 {
		return fmt.Errorf("a %s record lets nobody in", c.Purpose)
	}
	return nil
}

// validText checks a text a person wrote: valid UTF-8, of at most max
// characters, with no control character but, in one of several lines, a
// line feed, a carriage return or a tab.
func validText(field, s string, max int, lines bool) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s is not UTF-8", field)
	}
	if n := utf8.RuneCountInString(s); n > max {
		return fmt.Errorf("%s has %d characters, more than %d", field, n, max)
	}
	if strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && !(lines && (r == '\n' || r == '\r' || r == '\t'))
	}) >= 0 {
		return fmt.Errorf("%s holds a control character", field)
	}
	return nil
}

// ValidDisplayName checks a project's name: at most MaxDisplayName
// characters of UTF-8 on one line, with no control character. Empty is valid.
func ValidDisplayName(s string) error { return validText("display name", s, MaxDisplayName, false) }

// ValidDescription checks a project's description: at most MaxDescription
// characters of UTF-8, with no control character but line feeds, carriage
// returns and tabs. Empty is valid.
func ValidDescription(s string) error { return validText("description", s, MaxDescription, true) }

func (c Claims) validatePlacementChange() error {
	if err := c.validateNoMembers(); err != nil {
		return err
	}
	if c.PlacementGeneration < 1 {
		return fmt.Errorf("placement generation %d is not 1 or more", c.PlacementGeneration)
	}
	if c.Adopt && c.Purpose != PurposeClaim {
		return fmt.Errorf("a %s record adopts no namespace", c.Purpose)
	}
	return nil
}

func (c Claims) validateOwnerChange() error {
	if c.PlacementGeneration != 0 {
		return errors.New("an owner-change record carries no placement generation")
	}
	if c.Adopt {
		return errors.New("an owner-change record adopts no namespace")
	}
	if len(c.Owners) == 0 {
		return errors.New("an owner-change record lists at least one owner")
	}
	if c.OwnersGeneration < 1 {
		return fmt.Errorf("owners generation %d is not 1 or more", c.OwnersGeneration)
	}
	if err := ValidDisplayName(c.DisplayName); err != nil {
		return err
	}
	if err := ValidDescription(c.Description); err != nil {
		return err
	}
	if err := ValidEnabledCapabilities(c.EnabledCapabilities); err != nil {
		return err
	}
	if err := ValidHostApprovals(c.HostApprovals); err != nil {
		return err
	}
	if err := ValidLimitRaises(c.Limits); err != nil {
		return err
	}
	if err := ValidStops(c.Project, c.Stops, c.StopLifts); err != nil {
		return err
	}
	if err := ValidModelShares(c.ModelShares); err != nil {
		return err
	}
	if err := ValidPathApprovals(c.PathApprovals); err != nil {
		return err
	}
	if err := ValidAccessApprovals(c.AccessApprovals); err != nil {
		return err
	}
	for _, a := range c.AccessApprovals {
		if a.Project == c.Project {
			return fmt.Errorf("access approval: the project %s always calls itself", a.Project)
		}
	}
	role := map[string]string{}
	for _, l := range []struct {
		name   string
		emails []string
	}{{"owners", c.Owners}, {"editors", c.Editors}, {"viewers", c.Viewers}} {
		for i, e := range l.emails {
			if err := validEmail(e); err != nil {
				return fmt.Errorf("%s: %w", l.name, err)
			}
			if i > 0 && l.emails[i-1] >= e {
				return fmt.Errorf("%s are not sorted without repeats", l.name)
			}
			if other, ok := role[e]; ok {
				return fmt.Errorf("%q is in both %s and %s", e, other, l.name)
			}
			role[e] = l.name
		}
	}
	return nil
}

// Validate checks that the claims have the one shape of their purpose, as
// ValidateShape does, and that they may be believed at now: now is before
// exp, and iat is no more than ClockSkew after now. An expired record wraps
// ErrExpired, any other failure ErrInvalidRecord.
func (c Claims) Validate(now time.Time) error {
	if err := c.ValidateShape(); err != nil {
		return err
	}
	if now.Unix() >= c.Expiry {
		return fmt.Errorf("%w at %s", ErrExpired, c.ExpireTime().UTC().Format(time.RFC3339))
	}
	if c.IssueTime().After(now.Add(ClockSkew)) {
		return fmt.Errorf("%w: iat %s is in the future", ErrInvalidRecord, c.IssueTime().UTC().Format(time.RFC3339))
	}
	return nil
}

// SortOwners returns owners in lower case, sorted and without repeats, as
// an owner change carries them.
func SortOwners(owners []string) []string {
	out := make([]string, 0, len(owners))
	for _, o := range owners {
		out = append(out, strings.ToLower(o))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// CheckOwnerChange reports whether a broker that holds the members held,
// at the generation heldGeneration, applies the owner change c. It applies
// one of a higher generation. One of the same generation and the same
// members is the change it already applied, replayed: apply is false and
// the error nil. Any other, an older one or one of the same generation
// with other members, wraps ErrCounterStale, so a replayed older list never
// brings a removed person or role back. It does not compare the name, the
// description, the enabled capabilities, the host approvals, the limits, the
// stops, the model shares, the path approvals and the access approvals: the console
// raises the generation with each change of them, so one generation has one of each. A
// broker that holds none passes 0. c must be an owner change that Verify returned.
func (c Claims) CheckOwnerChange(heldGeneration int64, held Members) (apply bool, err error) {
	if c.Purpose != PurposeOwnerChange {
		return false, fmt.Errorf("%w: %s is not %s", ErrPurposeMismatch, c.Purpose, PurposeOwnerChange)
	}
	switch {
	case c.OwnersGeneration > heldGeneration:
		return true, nil
	case c.OwnersGeneration == heldGeneration && c.Members().Equal(held):
		return false, nil
	}
	return false, fmt.Errorf("%w: generation %d, and the broker holds %d", ErrCounterStale, c.OwnersGeneration, heldGeneration)
}

// CheckPlacementChange reports whether a broker that holds the placement
// generation heldGeneration, from a record of the purpose heldPurpose,
// applies the claim or release c. The broker keeps the generation in its
// own state, not on the root alone, and keeps it for at least Tombstone
// after it deletes the root. It applies one of a higher generation.
// One of the same generation and the same purpose is the record it already
// applied, replayed or signed again: apply is false and the error nil. Any
// other, an older one or one of the same generation with the other
// purpose, wraps ErrCounterStale, so a replayed release cannot release a
// project claimed again, and a replayed claim cannot revive a released
// one. A broker that holds none passes 0 and an empty purpose; any other
// held generation needs the purpose claim or release, or it is an error
// that wraps no sentinel. c must be a claim or a release that Verify
// returned.
func (c Claims) CheckPlacementChange(heldGeneration int64, heldPurpose Purpose) (apply bool, err error) {
	if c.Purpose != PurposeClaim && c.Purpose != PurposeRelease {
		return false, fmt.Errorf("%w: %s is not %s or %s", ErrPurposeMismatch, c.Purpose, PurposeClaim, PurposeRelease)
	}
	switch {
	case heldGeneration < 0:
		return false, fmt.Errorf("delegation: held placement generation %d is negative", heldGeneration)
	case heldGeneration == 0 && heldPurpose != "":
		return false, fmt.Errorf("delegation: held purpose %q with no held placement generation", heldPurpose)
	case heldGeneration > 0 && heldPurpose != PurposeClaim && heldPurpose != PurposeRelease:
		return false, fmt.Errorf("delegation: held placement generation %d with purpose %q, not %s or %s",
			heldGeneration, heldPurpose, PurposeClaim, PurposeRelease)
	}
	switch {
	case c.PlacementGeneration > heldGeneration:
		return true, nil
	case c.PlacementGeneration == heldGeneration && c.Purpose == heldPurpose:
		return false, nil
	}
	return false, fmt.Errorf("%w: %s generation %d, and the broker holds %s generation %d",
		ErrCounterStale, c.Purpose, c.PlacementGeneration, heldPurpose, heldGeneration)
}

// CheckClaim checks that firstWrite is the first-write record a claim c
// carries: a first write for the same issuer, audience, project and
// placement, by the same person, of an object of the root's API group and
// kind, rootAPIGroup and rootKind, which the broker's package configures,
// such as the ProjectRoot of its root definition. The object's name is
// for the broker to check against its root definition. A record of
// another purpose wraps ErrPurposeMismatch, and any other difference
// ErrObjectMismatch. Both must be records that Verify returned.
func (c Claims) CheckClaim(firstWrite Claims, rootAPIGroup, rootKind string) error {
	if c.Purpose != PurposeClaim {
		return fmt.Errorf("%w: %s is not %s", ErrPurposeMismatch, c.Purpose, PurposeClaim)
	}
	if firstWrite.Purpose != PurposeFirstWrite {
		return fmt.Errorf("%w: the claim carries a %s record, not %s", ErrPurposeMismatch, firstWrite.Purpose, PurposeFirstWrite)
	}
	switch {
	case firstWrite.Issuer != c.Issuer, firstWrite.Audience != c.Audience:
		return fmt.Errorf("%w: the first write has another issuer or audience than the claim", ErrObjectMismatch)
	case firstWrite.Project != c.Project, firstWrite.Placement != c.Placement:
		return fmt.Errorf("%w: the first write is for %s on %s, the claim for %s on %s", ErrObjectMismatch,
			firstWrite.Project, firstWrite.Placement, c.Project, c.Placement)
	case firstWrite.Subject != c.Subject, firstWrite.Email != c.Email:
		return fmt.Errorf("%w: the first write names another person than the claim", ErrObjectMismatch)
	case rootAPIGroup == "" || rootKind == "":
		return errors.New("delegation: CheckClaim needs the root's API group and kind")
	case firstWrite.APIGroup != rootAPIGroup, firstWrite.Kind != rootKind:
		return fmt.Errorf("%w: the first write is for a %s of %s, not the root, a %s of %s", ErrObjectMismatch,
			firstWrite.Kind, firstWrite.APIGroup, rootKind, rootAPIGroup)
	}
	return nil
}
