// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
)

// AccessApproval is one opening of a project that an owner of it approved. It lets in
// either one app of another project at one service (App is true), or a block of
// addresses at the project's names. A cluster turns it into a policy of the mesh.
type AccessApproval struct {
	// Project and ServiceAccount are the app that may call, which is in another
	// project, and Service is the one of this project that it may call, whether or not
	// each exists now.
	Project        string `json:"project,omitempty"`
	ServiceAccount string `json:"service_account,omitempty"`
	Service        string `json:"service,omitempty"`
	// Methods and Paths are what it may call, each sorted and without repeats. No
	// method is each one, and no path is each one.
	Methods []string `json:"methods,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	// Time is when the owner approved the app, in seconds since the epoch. A project
	// that took the name of the calling one later is somebody else, so the approval
	// is not for it.
	Time int64 `json:"time,omitempty"`
	// Addresses is a block of addresses, such as 203.0.113.0/24. With it, no other
	// field but Approver is set.
	Addresses string `json:"addresses,omitempty"`
	// Approver is the WorkOS user id of the owner who approved it. Two approvals that
	// differ in it alone are the same one.
	Approver string `json:"approver"`
}

// AccessMethods are the methods that an approval may name.
var AccessMethods = []string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"}

// The first word of the text of an approval.
const (
	accessApp       = "App"
	accessAddresses = "Addresses"
)

var (
	projectPattern = regexp.MustCompile(`^` + dnsLabel + `$`)
	// accessPathPattern has no space and no comma, which part the paths and the
	// approvals, no %, which a proxy and an app can read in two ways, and a * at the end
	// of a path alone, after a slash.
	accessPathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._~:@+=-]+)*/?$`)
)

// App reports whether the approval is for an app, and not for addresses.
func (a AccessApproval) App() bool { return a.Addresses == "" }

// String returns the approval as a cluster keeps it:
// `App/{project}/{service account}/{service} {time} {methods} {path}...`, where the
// methods are joined with + and are * for each one, or `Addresses/{block}`. It has no
// comma, and does not say who approved.
func (a AccessApproval) String() string {
	if !a.App() {
		return accessAddresses + "/" + a.Addresses
	}
	methods := "*"
	if len(a.Methods) > 0 {
		methods = strings.Join(a.Methods, "+")
	}
	s := fmt.Sprintf("%s/%s/%s/%s %d %s", accessApp, a.Project, a.ServiceAccount, a.Service, a.Time, methods)
	for _, p := range a.Paths {
		s += " " + p
	}
	return s
}

// Validate checks each field of the approval.
func (a AccessApproval) Validate() error {
	if err := a.validateKept(); err != nil {
		return err
	}
	if !subjectPattern.MatchString(a.Approver) {
		return fmt.Errorf("approver %q is not a WorkOS user id", a.Approver)
	}
	return nil
}

func (a AccessApproval) validateKept() error {
	if !a.App() {
		if a.Project != "" || a.ServiceAccount != "" || a.Service != "" || len(a.Methods) > 0 || len(a.Paths) > 0 || a.Time != 0 {
			return errors.New("an approval is for an app or for addresses, and not for both")
		}
		return ValidAddresses(a.Addresses)
	}
	if err := ValidCaller(a.Project, a.ServiceAccount); err != nil {
		return err
	}
	if !projectPattern.MatchString(a.Service) {
		return fmt.Errorf("service %q is not the name of a Service", a.Service)
	}
	// 9999-12-31, the last time that a Timestamp has.
	if a.Time <= 0 || a.Time > 253402300799 {
		return fmt.Errorf("the approval of an app has the time %d, which is none", a.Time)
	}
	if err := ValidAccessMethods(a.Methods); err != nil {
		return err
	}
	return ValidAccessPaths(a.Paths)
}

// ValidCaller reports whether an owner may let in the app that runs as the
// ServiceAccount of the project. Every pod that names none runs as default, so an app
// needs one of its own.
func ValidCaller(project, serviceAccount string) error {
	if !projectPattern.MatchString(project) {
		return fmt.Errorf("project %q is not the ID of a project", project)
	}
	if len(serviceAccount) > 253 || !namePattern.MatchString(serviceAccount) {
		return fmt.Errorf("service account %q is not the name of a ServiceAccount", serviceAccount)
	}
	if serviceAccount == "default" {
		return errors.New("the service account is default, which every pod without one shares: give the app one of its own")
	}
	return nil
}

// ValidAccessMethods checks the methods of an approval.
func ValidAccessMethods(list []string) error {
	for i, m := range list {
		if !slices.Contains(AccessMethods, m) {
			return fmt.Errorf("method %q is none of %s", m, strings.Join(AccessMethods, ", "))
		}
		if i > 0 && list[i-1] >= m {
			return errors.New("the methods are not sorted without repeats")
		}
	}
	return nil
}

// ValidAccessPaths checks the paths of an approval: at most MaxAccessPaths. Each is a
// whole path, or the start of one up to a slash and then a *, which stands for each
// path below it and not for the start itself.
func ValidAccessPaths(list []string) error {
	if len(list) > MaxAccessPaths {
		return fmt.Errorf("%d paths, more than %d", len(list), MaxAccessPaths)
	}
	for i, p := range list {
		start, below := strings.CutSuffix(p, "*")
		if len(p) > 200 || !strings.HasPrefix(start, "/") || below && (start == "/" || !strings.HasSuffix(start, "/")) || !accessPathPattern.MatchString(start) {
			return fmt.Errorf("path %q is not a path such as /api/orders, or /api/orders/* for each one below it", p)
		}
		for _, s := range strings.Split(start, "/") {
			if s == "." || s == ".." {
				return fmt.Errorf("path %q has the segment %s", p, s)
			}
		}
		if i > 0 && list[i-1] >= p {
			return errors.New("the paths are not sorted without repeats")
		}
	}
	return nil
}

// ValidAddresses reports whether v is a block of addresses, written from its start,
// that is not every address.
func ValidAddresses(v string) error {
	p, err := netip.ParsePrefix(v)
	if err != nil || p.Addr().Is4In6() || p.Bits() == 0 {
		return fmt.Errorf("%q is not a block of addresses, such as 203.0.113.0/24", v)
	}
	if m := p.Masked().String(); m != v {
		return fmt.Errorf("%q is not the start of a block: write %s", v, m)
	}
	return nil
}

// ParseAccessApproval reads what String returned. The approval has no Approver.
func ParseAccessApproval(v string) (AccessApproval, error) {
	kind, rest, _ := strings.Cut(v, "/")
	switch kind {
	case accessAddresses:
		a := AccessApproval{Addresses: rest}
		if rest == "" {
			break
		}
		return a, a.validateKept()
	case accessApp:
		f := strings.Split(rest, " ")
		app := strings.Split(f[0], "/")
		if len(f) < 3 || len(app) != 3 {
			break
		}
		at, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || strconv.FormatInt(at, 10) != f[1] {
			break
		}
		a := AccessApproval{Project: app[0], ServiceAccount: app[1], Service: app[2], Time: at}
		if f[2] != "*" {
			a.Methods = strings.Split(f[2], "+")
		}
		if len(f) > 3 {
			a.Paths = f[3:]
		}
		return a, a.validateKept()
	}
	return AccessApproval{}, fmt.Errorf("%q is not the approval of an app or of addresses", v)
}

// ValidAccessApprovals checks the list of an owner change: at most MaxAccessApprovals,
// of at most MaxAccessApprovalsSize bytes together, sorted by String and without
// repeats.
func ValidAccessApprovals(list []AccessApproval) error {
	if len(list) > MaxAccessApprovals {
		return fmt.Errorf("%d access approvals, more than %d", len(list), MaxAccessApprovals)
	}
	size := 0
	for i, a := range list {
		if err := a.Validate(); err != nil {
			return fmt.Errorf("access approval: %w", err)
		}
		if size += len(a.String()) + 1; size-1 > MaxAccessApprovalsSize {
			return fmt.Errorf("the access approvals have more than %d bytes", MaxAccessApprovalsSize)
		}
		if i > 0 && list[i-1].String() >= a.String() {
			return errors.New("access approvals are not sorted without repeats")
		}
	}
	return nil
}

// SortAccessApprovals returns list as an owner change carries it: sorted by String, and
// of two that differ in the approver alone the first.
func SortAccessApprovals(list []AccessApproval) []AccessApproval {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b AccessApproval) int { return cmp.Compare(a.String(), b.String()) })
	return slices.CompactFunc(out, func(a, b AccessApproval) bool { return a.String() == b.String() })
}

// Proto returns the approval as the proto message that documents it.
func (a AccessApproval) Proto() *delegationv1.AccessApproval {
	m := &delegationv1.AccessApproval{
		Project: a.Project, ServiceAccount: a.ServiceAccount, Service: a.Service, Methods: a.Methods, Paths: a.Paths,
		Addresses: a.Addresses, Approver: a.Approver,
	}
	if a.Time != 0 {
		m.ApproveTime = stopTime(a.Time)
	}
	return m
}

// AccessApprovalsProto returns the approvals as proto messages.
func AccessApprovalsProto(list []AccessApproval) []*delegationv1.AccessApproval {
	var out []*delegationv1.AccessApproval
	for _, a := range list {
		out = append(out, a.Proto())
	}
	return out
}

// AccessApprovalFromProto returns the approval of a proto message. It does not validate
// it.
func AccessApprovalFromProto(m *delegationv1.AccessApproval) AccessApproval {
	return AccessApproval{
		Project: m.GetProject(), ServiceAccount: m.GetServiceAccount(), Service: m.GetService(), Methods: m.GetMethods(), Paths: m.GetPaths(),
		Time: m.GetApproveTime().GetSeconds(), Addresses: m.GetAddresses(), Approver: m.GetApprover(),
	}
}

// AccessApprovalsFromProto returns the approvals of proto messages. It does not
// validate them.
func AccessApprovalsFromProto(list []*delegationv1.AccessApproval) []AccessApproval {
	var out []AccessApproval
	for _, m := range list {
		out = append(out, AccessApprovalFromProto(m))
	}
	return out
}
