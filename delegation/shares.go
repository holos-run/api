// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
)

// ModelShare is the most that one app or agent of a project may spend on models
// in a day, which an owner of the project set. It is a limit and not a reserve:
// the project's own budget, which the platform team sets in Git, holds over all of
// them.
type ModelShare struct {
	// Kind and Name are those of the app or agent, such as a Workload or an
	// Agent, whether or not it exists now.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Amount is the share in US dollars for a day, as FormatModelShareAmount
	// writes it, such as 2.50.
	Amount string `json:"amount"`
	// Setter is the WorkOS user id of the owner who set it.
	Setter string `json:"setter"`
}

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.[0-9]{2}$`)

// Key returns the app or agent of the share, `{kind}/{name}`, by which the list of an
// owner change is sorted. A project has one share for each.
func (s ModelShare) Key() string { return s.Kind + "/" + s.Name }

// String returns the share as a cluster keeps it, `{kind}/{name}/{amount}`. It has no
// comma, and does not say who set it.
func (s ModelShare) String() string { return s.Key() + "/" + s.Amount }

// Cents returns the share in cents.
func (s ModelShare) Cents() (int64, error) { return ParseModelShareAmount(s.Amount) }

// ParseModelShareAmount returns the cents of an amount in dollars, which has two
// digits after the point and is from 0.01 to MaxModelShareCents.
func ParseModelShareAmount(s string) (int64, error) {
	if !amountPattern.MatchString(s) {
		return 0, fmt.Errorf("amount %.40q is not dollars and cents, such as 2.50", s)
	}
	n, err := strconv.ParseInt(strings.Replace(s, ".", "", 1), 10, 64)
	if err != nil {
		return 0, err
	}
	if n < 1 || n > MaxModelShareCents {
		return 0, fmt.Errorf("amount %s is not from 0.01 to %s dollars", s, FormatModelShareAmount(MaxModelShareCents))
	}
	return n, nil
}

// FormatModelShareAmount writes cents as an amount in dollars, such as 2.50.
func FormatModelShareAmount(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }

// Validate checks each field of the share.
func (s ModelShare) Validate() error {
	if err := s.validateKept(); err != nil {
		return err
	}
	if !subjectPattern.MatchString(s.Setter) {
		return fmt.Errorf("setter %q is not a WorkOS user id", s.Setter)
	}
	return nil
}

func (s ModelShare) validateKept() error {
	if !kindPattern.MatchString(s.Kind) {
		return fmt.Errorf("kind %q is not a Kubernetes kind", s.Kind)
	}
	if len(s.Name) > 253 || !namePattern.MatchString(s.Name) {
		return fmt.Errorf("name %q is not a DNS subdomain", s.Name)
	}
	_, err := s.Cents()
	return err
}

// ParseModelShare reads what String returned. The share has no Setter.
func ParseModelShare(v string) (ModelShare, error) {
	p := strings.Split(v, "/")
	if len(p) != 3 {
		return ModelShare{}, fmt.Errorf("%q is not a kind, a name and an amount", v)
	}
	s := ModelShare{Kind: p[0], Name: p[1], Amount: p[2]}
	return s, s.validateKept()
}

// ValidModelShares checks the list of an owner change: at most MaxModelShares,
// sorted by Key and without repeats. The shares may add up to more than the budget
// of the project.
func ValidModelShares(list []ModelShare) error {
	if len(list) > MaxModelShares {
		return fmt.Errorf("%d model shares, more than %d", len(list), MaxModelShares)
	}
	for i, s := range list {
		if err := s.Validate(); err != nil {
			return fmt.Errorf("model share: %w", err)
		}
		if i > 0 && list[i-1].Key() >= s.Key() {
			return errors.New("model shares are not sorted without repeats")
		}
	}
	return nil
}

// SortModelShares returns list sorted by Key, as an owner change carries it.
func SortModelShares(list []ModelShare) []ModelShare {
	out := slices.Clone(list)
	slices.SortFunc(out, func(a, b ModelShare) int { return cmp.Compare(a.Key(), b.Key()) })
	return out
}

// Proto returns the share as the proto message that documents it.
func (s ModelShare) Proto() *delegationv1.ModelShare {
	return &delegationv1.ModelShare{Kind: s.Kind, Name: s.Name, Amount: s.Amount, Setter: s.Setter}
}

// ModelSharesProto returns the shares as proto messages.
func ModelSharesProto(list []ModelShare) []*delegationv1.ModelShare {
	var out []*delegationv1.ModelShare
	for _, s := range list {
		out = append(out, s.Proto())
	}
	return out
}

// ModelSharesFromProto returns the shares of proto messages. It does not validate
// them.
func ModelSharesFromProto(list []*delegationv1.ModelShare) []ModelShare {
	var out []ModelShare
	for _, m := range list {
		out = append(out, ModelShare{Kind: m.GetKind(), Name: m.GetName(), Amount: m.GetAmount(), Setter: m.GetSetter()})
	}
	return out
}
