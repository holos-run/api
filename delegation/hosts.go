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

// KindPod is the Kind of a HostApproval for ordinary pods. Its Name is then the
// value of their label app.kubernetes.io/name.
const KindPod = "Pod"

// HostApproval is one host outside the cluster that an owner of a project
// approved for one app or agent of it.
type HostApproval struct {
	// Kind and Name are those of the object that names the host, such as a
	// Workload. For ordinary pods, which name none, Kind is KindPod.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Host is the host's name in lower case, never an address, and with no
	// wildcard, scheme, port or dot at the end.
	Host string `json:"host"`
	// Approver is the WorkOS user id of the owner who approved it. Two
	// approvals that differ in it alone are the same one.
	Approver string `json:"approver"`
}

var (
	hostPattern = regexp.MustCompile(`^(` + dnsLabel + `\.)+[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	// labelPattern is the value of a label.
	labelPattern = regexp.MustCompile(`^[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$`)
)

// String returns the approval as a cluster keeps it, `{kind}/{name}/{host}`. It
// has no comma, and does not say who approved.
func (a HostApproval) String() string { return a.Kind + "/" + a.Name + "/" + a.Host }

// Validate checks each field of the approval.
func (a HostApproval) Validate() error {
	if err := a.validateKey(); err != nil {
		return err
	}
	if !subjectPattern.MatchString(a.Approver) {
		return fmt.Errorf("approver %q is not a WorkOS user id", a.Approver)
	}
	return nil
}

func (a HostApproval) validateKey() error {
	if !kindPattern.MatchString(a.Kind) {
		return fmt.Errorf("kind %q is not a Kubernetes kind", a.Kind)
	}
	if a.Kind == KindPod {
		if !labelPattern.MatchString(a.Name) {
			return fmt.Errorf("name %q is not the value of a label", a.Name)
		}
	} else if len(a.Name) > 253 || !namePattern.MatchString(a.Name) {
		return fmt.Errorf("name %q is not a DNS subdomain", a.Name)
	}
	return ValidHost(a.Host)
}

// ParseHostApproval reads what String returned. The approval has no Approver.
func ParseHostApproval(s string) (HostApproval, error) {
	p := strings.Split(s, "/")
	if len(p) != 3 {
		return HostApproval{}, fmt.Errorf("%q is not a kind, a name and a host", s)
	}
	a := HostApproval{Kind: p[0], Name: p[1], Host: p[2]}
	return a, a.validateKey()
}

// ValidHost reports whether host is a name that an owner may approve: a DNS
// name in lower case with a dot in it, whose last label starts with a letter, so
// that it is never an address.
func ValidHost(host string) error {
	if len(host) > 253 || !hostPattern.MatchString(host) {
		return fmt.Errorf("host %q is not the name of a host, in lower case and with a dot in it", host)
	}
	return nil
}

// ValidHostApprovals checks the list of an owner change: at most
// MaxHostApprovals, of at most MaxHostApprovalsSize bytes together, sorted by
// String and without repeats.
func ValidHostApprovals(list []HostApproval) error {
	if len(list) > MaxHostApprovals {
		return fmt.Errorf("%d host approvals, more than %d", len(list), MaxHostApprovals)
	}
	size := 0
	for i, a := range list {
		if err := a.Validate(); err != nil {
			return fmt.Errorf("host approval: %w", err)
		}
		if size += len(a.String()) + 1; size-1 > MaxHostApprovalsSize {
			return fmt.Errorf("the host approvals have more than %d bytes", MaxHostApprovalsSize)
		}
		if i > 0 && list[i-1].String() >= a.String() {
			return errors.New("host approvals are not sorted without repeats")
		}
	}
	return nil
}

// SortHostApprovals returns list as an owner change carries it: sorted by
// String, and of two that differ in the approver alone the first.
func SortHostApprovals(list []HostApproval) []HostApproval {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b HostApproval) int { return cmp.Compare(a.String(), b.String()) })
	return slices.CompactFunc(out, func(a, b HostApproval) bool { return a.String() == b.String() })
}

// Proto returns the approval as the proto message that documents it.
func (a HostApproval) Proto() *delegationv1.HostApproval {
	return &delegationv1.HostApproval{Kind: a.Kind, Name: a.Name, Host: a.Host, Approver: a.Approver}
}

// HostApprovalsProto returns the approvals as proto messages.
func HostApprovalsProto(list []HostApproval) []*delegationv1.HostApproval {
	var out []*delegationv1.HostApproval
	for _, a := range list {
		out = append(out, a.Proto())
	}
	return out
}

// HostApprovalsFromProto returns the approvals of proto messages. It does not
// validate them.
func HostApprovalsFromProto(list []*delegationv1.HostApproval) []HostApproval {
	var out []HostApproval
	for _, m := range list {
		out = append(out, HostApproval{Kind: m.GetKind(), Name: m.GetName(), Host: m.GetHost(), Approver: m.GetApprover()})
	}
	return out
}
