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

// LimitRaise is one limit of a project on a cluster that an owner of the
// project raised above the platform's default.
type LimitRaise struct {
	// Figure is the name of the limit in the ResourceQuota of the project's
	// namespace, such as requests.memory.
	Figure string `json:"figure"`
	// Value is the limit as FormatLimit writes it, without the room that the
	// platform adds for the restore of a database.
	Value string `json:"value"`
	// Raiser is the WorkOS user id of the owner who raised it.
	Raiser string `json:"raiser"`
}

const (
	// maxLimitDigits keeps an amount far from the end of an int64, also
	// after a cluster adds to it.
	maxLimitDigits = 9
)

var countPattern = regexp.MustCompile(`^count/[a-z]([-a-z0-9]{0,61}[a-z0-9])?(\.` + dnsLabel + `)+$`)

type limitUnit int

const (
	unitCount limitUnit = iota
	unitMillicores
	unitMebibytes
)

func unitOf(figure string) (limitUnit, error) {
	switch figure {
	case "requests.cpu":
		return unitMillicores, nil
	case "requests.memory", "limits.memory", "requests.storage":
		return unitMebibytes, nil
	case "pods":
		return unitCount, nil
	}
	if len(figure) <= 253 && countPattern.MatchString(figure) {
		return unitCount, nil
	}
	return 0, fmt.Errorf("figure %.80q is not a limit that an owner may raise", figure)
}

// ValidLimitFigure reports whether figure names a limit that an owner may
// raise: requests.cpu, requests.memory, limits.memory, requests.storage, pods,
// or count/RESOURCE.GROUP for how many objects of a kind a project may have.
func ValidLimitFigure(figure string) error {
	_, err := unitOf(figure)
	return err
}

// ParseLimit returns the amount that s, a limit of figure, is: millicores for
// requests.cpu, MiB for memory and storage, and the number for a count. It takes
// a whole number, with the unit m or none for CPU and Mi or Gi for memory and
// storage, and 0 with no unit for each. FormatLimit writes the amount back.
func ParseLimit(figure, s string) (int64, error) {
	u, err := unitOf(figure)
	if err != nil {
		return 0, err
	}
	digits, scale := s, int64(1)
	var want string
	switch u {
	case unitMillicores:
		want = "such as 4 or 2500m"
		if d, ok := strings.CutSuffix(s, "m"); ok {
			digits = d
		} else {
			scale = 1000
		}
	case unitMebibytes:
		want = "such as 16Gi or 1536Mi"
		if d, ok := strings.CutSuffix(s, "Gi"); ok {
			digits, scale = d, 1024
		} else if d, ok := strings.CutSuffix(s, "Mi"); ok {
			digits = d
		} else if s != "0" {
			digits = ""
		}
	default:
		want = "a whole number"
	}
	bad := digits == "" || len(digits) > maxLimitDigits || (len(digits) > 1 && digits[0] == '0') ||
		strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' })
	if bad {
		return 0, fmt.Errorf("%s %.40q is not a limit, %s", figure, s, want)
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", figure, err)
	}
	return n * scale, nil
}

// FormatLimit writes an amount of figure as Kubernetes writes it back: in the
// largest unit that keeps it whole, such as 4 for 4000 millicores and 1Gi for
// 1024 MiB. A figure that is not a limit is written as a count.
func FormatLimit(figure string, amount int64) string {
	u, err := unitOf(figure)
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	switch {
	case err != nil || amount == 0 || u == unitCount:
		return n(amount)
	case u == unitMillicores && amount%1000 == 0:
		return n(amount / 1000)
	case u == unitMillicores:
		return n(amount) + "m"
	case amount%1024 == 0:
		return n(amount/1024) + "Gi"
	}
	return n(amount) + "Mi"
}

// Validate checks each field of the raise: Value is above 0 and written as
// FormatLimit writes it, so that one limit has one form.
func (r LimitRaise) Validate() error {
	n, err := ParseLimit(r.Figure, r.Value)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%s is 0", r.Figure)
	}
	if want := FormatLimit(r.Figure, n); r.Value != want {
		return fmt.Errorf("%s %q is not written as %q", r.Figure, r.Value, want)
	}
	if !subjectPattern.MatchString(r.Raiser) {
		return fmt.Errorf("raiser %q is not a WorkOS user id", r.Raiser)
	}
	return nil
}

// ValidLimitRaises checks the list of an owner change: at most MaxLimitRaises,
// sorted by figure and without repeats.
func ValidLimitRaises(list []LimitRaise) error {
	if len(list) > MaxLimitRaises {
		return fmt.Errorf("%d limits, more than %d", len(list), MaxLimitRaises)
	}
	for i, r := range list {
		if err := r.Validate(); err != nil {
			return fmt.Errorf("limit: %w", err)
		}
		if i > 0 && list[i-1].Figure >= r.Figure {
			return errors.New("limits are not sorted without repeats")
		}
	}
	return nil
}

// SortLimitRaises returns list sorted by figure, as an owner change carries it.
func SortLimitRaises(list []LimitRaise) []LimitRaise {
	out := slices.Clone(list)
	slices.SortFunc(out, func(a, b LimitRaise) int { return cmp.Compare(a.Figure, b.Figure) })
	return out
}

// Proto returns the raise as the proto message that documents it.
func (r LimitRaise) Proto() *delegationv1.LimitRaise {
	return &delegationv1.LimitRaise{Figure: r.Figure, Value: r.Value, Raiser: r.Raiser}
}

// LimitRaisesProto returns the raises as proto messages.
func LimitRaisesProto(list []LimitRaise) []*delegationv1.LimitRaise {
	var out []*delegationv1.LimitRaise
	for _, r := range list {
		out = append(out, r.Proto())
	}
	return out
}

// LimitRaisesFromProto returns the raises of proto messages. It does not
// validate them.
func LimitRaisesFromProto(list []*delegationv1.LimitRaise) []LimitRaise {
	var out []LimitRaise
	for _, m := range list {
		out = append(out, LimitRaise{Figure: m.GetFigure(), Value: m.GetValue(), Raiser: m.GetRaiser()})
	}
	return out
}
