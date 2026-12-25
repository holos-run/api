// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
)

// PathWay is how a program that calls a path proves who it is.
type PathWay string

// The ways, as a Workload names them.
const (
	// PathWayGitHub is GitHub's signature of a webhook, and PathWayStandard one of
	// Standard Webhooks, with a key of a Secret of the project.
	PathWayGitHub   PathWay = "github"
	PathWayStandard PathWay = "standard-webhooks"
	// PathWayToken is a token of an issuer that the platform lists.
	PathWayToken PathWay = "token"
	// PathWayCluster is a token that the cluster gave to a pod of the project.
	PathWayCluster PathWay = "cluster-token"
)

// PathApproval is one path of an app that an owner of a project opened to programs,
// with the way they prove who they are. A change of any of it is another approval.
type PathApproval struct {
	// Kind and Name are those of the app, such as a Workload, whether or not it
	// exists now.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Path is the whole path, as ValidPath takes it.
	Path string  `json:"path"`
	Way  PathWay `json:"way"`
	// Secret and Key name the secret of a signature, in a Secret of the project.
	Secret string `json:"secret,omitempty"`
	Key    string `json:"key,omitempty"`
	// Issuer is the issuer of a token, and Subjects are those of it that may call.
	// One that ends in * is a prefix.
	Issuer   string   `json:"issuer,omitempty"`
	Subjects []string `json:"subjects,omitempty"`
	// Approver is the WorkOS user id of the owner who approved it. Two approvals
	// that differ in it alone are the same one.
	Approver string `json:"approver"`
}

var (
	// openPathPattern is a path with no empty segment, and none that starts with a
	// dot, so that every program reads it the same way.
	openPathPattern   = regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9._~-]*)+/?$`)
	secretKeyPattern  = regexp.MustCompile(`^[-._a-zA-Z0-9]+$`)
	pathIssuerPattern = regexp.MustCompile(`^https://[a-z0-9][-.a-z0-9]*(:[0-9]+)?(/[-A-Za-z0-9._~/]*)?$`)
	// pathSubjectPattern has no space and no comma, which part the subjects and the
	// approvals.
	pathSubjectPattern = regexp.MustCompile(`^[A-Za-z0-9][-A-Za-z0-9:/@._+=|~]*[*]?$`)
)

// String returns the approval as a cluster keeps it: `{kind}/{name}{path} {way}`, then
// `{secret}/{key}` of a signature, or `{issuer} {subject}...` of a token, with a space
// between each two. It has no comma, and does not say who approved.
func (a PathApproval) String() string {
	s := a.Kind + "/" + a.Name + a.Path + " " + string(a.Way)
	if a.Secret != "" || a.Key != "" {
		s += " " + a.Secret + "/" + a.Key
	}
	if a.Issuer != "" {
		s += " " + a.Issuer
	}
	for _, v := range a.Subjects {
		s += " " + v
	}
	return s
}

// Validate checks each field of the approval.
func (a PathApproval) Validate() error {
	if err := a.validateKept(); err != nil {
		return err
	}
	if !subjectPattern.MatchString(a.Approver) {
		return fmt.Errorf("approver %q is not a WorkOS user id", a.Approver)
	}
	return nil
}

func (a PathApproval) validateKept() error {
	if !kindPattern.MatchString(a.Kind) {
		return fmt.Errorf("kind %q is not a Kubernetes kind", a.Kind)
	}
	if len(a.Name) > 253 || !namePattern.MatchString(a.Name) {
		return fmt.Errorf("name %q is not a DNS subdomain", a.Name)
	}
	if err := ValidPath(a.Path); err != nil {
		return err
	}
	signed, token := a.Secret != "" || a.Key != "", a.Issuer != "" || len(a.Subjects) > 0
	switch a.Way {
	case PathWayGitHub, PathWayStandard:
		if token {
			return fmt.Errorf("the way %s has no issuer and no subjects", a.Way)
		}
		if len(a.Secret) > 253 || !namePattern.MatchString(a.Secret) {
			return fmt.Errorf("secret %q is not the name of a Secret", a.Secret)
		}
		if len(a.Key) > 253 || !secretKeyPattern.MatchString(a.Key) {
			return fmt.Errorf("key %q is not a key of a Secret", a.Key)
		}
	case PathWayToken:
		if signed {
			return errors.New("the way token has no Secret")
		}
		if len(a.Issuer) > 253 || !pathIssuerPattern.MatchString(a.Issuer) {
			return fmt.Errorf("issuer %q is not the https URL of an issuer", a.Issuer)
		}
		if len(a.Subjects) == 0 || len(a.Subjects) > MaxPathSubjects {
			return fmt.Errorf("%d subjects are not from 1 to %d", len(a.Subjects), MaxPathSubjects)
		}
		for i, s := range a.Subjects {
			if len(s) > 253 || !pathSubjectPattern.MatchString(s) {
				return fmt.Errorf("subject %q is not the subject of a token, or the start of one and a *", s)
			}
			if slices.Contains(a.Subjects[:i], s) {
				return fmt.Errorf("subject %q is there twice", s)
			}
		}
	case PathWayCluster:
		if signed || token {
			return errors.New("the way cluster-token has no Secret, issuer or subjects")
		}
	default:
		return fmt.Errorf("way %q is none that a program proves itself by", a.Way)
	}
	return nil
}

// ValidPath reports whether path is one that an owner may open to programs: at most
// 200 letters, digits and ._~- in segments, with no empty one and none that starts
// with a dot. The whole app, /, is none, and /oauth2 is the platform's own.
func ValidPath(path string) error {
	if len(path) > 200 || !openPathPattern.MatchString(path) {
		return fmt.Errorf("path %q is not one that can be opened, such as /hooks/github", path)
	}
	if path == "/oauth2" || strings.HasPrefix(path, "/oauth2/") {
		return fmt.Errorf("path %q is the platform's own", path)
	}
	return nil
}

// ParsePathApproval reads what String returned. The approval has no Approver.
func ParsePathApproval(v string) (PathApproval, error) {
	bad := func() (PathApproval, error) {
		return PathApproval{}, fmt.Errorf("%q is not an app, a path and a way", v)
	}
	f := strings.Split(v, " ")
	app := strings.SplitN(f[0], "/", 3)
	if len(f) < 2 || len(app) != 3 {
		return bad()
	}
	a := PathApproval{Kind: app[0], Name: app[1], Path: "/" + app[2], Way: PathWay(f[1])}
	switch rest := f[2:]; {
	case len(rest) == 0:
	case a.Way == PathWayToken:
		a.Issuer = rest[0]
		if len(rest) > 1 {
			a.Subjects = rest[1:]
		}
	case len(rest) == 1:
		var ok bool
		if a.Secret, a.Key, ok = strings.Cut(rest[0], "/"); !ok {
			return bad()
		}
	default:
		return bad()
	}
	return a, a.validateKept()
}

// ValidPathApprovals checks the list of an owner change: at most MaxPathApprovals,
// of at most MaxPathApprovalsSize bytes together, sorted by String and without
// repeats.
func ValidPathApprovals(list []PathApproval) error {
	if len(list) > MaxPathApprovals {
		return fmt.Errorf("%d path approvals, more than %d", len(list), MaxPathApprovals)
	}
	size := 0
	for i, a := range list {
		if err := a.Validate(); err != nil {
			return fmt.Errorf("path approval: %w", err)
		}
		if size += len(a.String()) + 1; size-1 > MaxPathApprovalsSize {
			return fmt.Errorf("the path approvals have more than %d bytes", MaxPathApprovalsSize)
		}
		if i > 0 && list[i-1].String() >= a.String() {
			return errors.New("path approvals are not sorted without repeats")
		}
	}
	return nil
}

// SortPathApprovals returns list as an owner change carries it: sorted by String, and
// of two that differ in the approver alone the first.
func SortPathApprovals(list []PathApproval) []PathApproval {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b PathApproval) int { return cmp.Compare(a.String(), b.String()) })
	return slices.CompactFunc(out, func(a, b PathApproval) bool { return a.String() == b.String() })
}

// Proto returns the approval as the proto message that documents it.
func (a PathApproval) Proto() *delegationv1.PathApproval {
	return &delegationv1.PathApproval{
		Kind: a.Kind, Name: a.Name, Path: a.Path, Way: string(a.Way),
		Secret: a.Secret, Key: a.Key, Issuer: a.Issuer, Subjects: a.Subjects, Approver: a.Approver,
	}
}

// PathApprovalsProto returns the approvals as proto messages.
func PathApprovalsProto(list []PathApproval) []*delegationv1.PathApproval {
	var out []*delegationv1.PathApproval
	for _, a := range list {
		out = append(out, a.Proto())
	}
	return out
}

// PathApprovalFromProto returns the approval of a proto message. It does not validate
// it.
func PathApprovalFromProto(m *delegationv1.PathApproval) PathApproval {
	return PathApproval{
		Kind: m.GetKind(), Name: m.GetName(), Path: m.GetPath(), Way: PathWay(m.GetWay()),
		Secret: m.GetSecret(), Key: m.GetKey(), Issuer: m.GetIssuer(), Subjects: m.GetSubjects(), Approver: m.GetApprover(),
	}
}

// PathApprovalsFromProto returns the approvals of proto messages. It does not validate
// them.
func PathApprovalsFromProto(list []*delegationv1.PathApproval) []PathApproval {
	var out []PathApproval
	for _, m := range list {
		out = append(out, PathApprovalFromProto(m))
	}
	return out
}
