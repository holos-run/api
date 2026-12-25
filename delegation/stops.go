// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
)

// KindProject is the Kind of a Stop of everything in a project. Its Name is
// then the project's ID.
const KindProject = "Project"

// StopAuthority says whose stop one is. An owner of the project and the platform
// team can each stop the same app: it runs again once neither stop is left.
type StopAuthority string

const (
	// StopByOwner is the stop of an owner of the project.
	StopByOwner StopAuthority = "owner"
	// StopByPlatformTeam is the stop of the platform team, which no owner lifts.
	StopByPlatformTeam StopAuthority = "platform-team"
)

// StopTarget names one stop of a project: what is stopped, and by whose
// authority.
type StopTarget struct {
	// Kind and Name are those of the object that is stopped, such as an Agent or
	// a Workload, whether or not it exists now. For everything in the project,
	// Kind is KindProject and Name the project's ID.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Authority is whose stop it is.
	Authority StopAuthority `json:"authority"`
}

// String returns the target as `{kind}/{name}/{authority}`, by which the lists
// of an owner change are sorted.
func (t StopTarget) String() string { return t.Kind + "/" + t.Name + "/" + string(t.Authority) }

// Stop is a stop that a person made in the console.
type Stop struct {
	StopTarget
	// Reason is why, in the person's words, on one line.
	Reason string `json:"reason"`
	// Person is the WorkOS user id of the person who made it, and Email their
	// address, in lower case.
	Person string `json:"person"`
	Email  string `json:"email"`
	// Time is when they made it, in seconds since the epoch.
	Time int64 `json:"time"`
}

// StopLift is a person's lift of the stop that its StopTarget names.
type StopLift struct {
	StopTarget
	// LifterAuthority is by what right the person lifts it. An owner does not
	// lift a stop of the platform team.
	LifterAuthority StopAuthority `json:"lifter_authority"`
	// Person, Email and Time say who lifted it and when, as those of a Stop.
	Person string `json:"person"`
	Email  string `json:"email"`
	Time   int64  `json:"time"`
}

// Allowed reports whether the person of the lift may lift the stop.
func (l StopLift) Allowed() bool {
	return l.LifterAuthority == StopByPlatformTeam || l.Authority == StopByOwner
}

// Validate checks each field of the target.
func (t StopTarget) Validate() error {
	if !kindPattern.MatchString(t.Kind) {
		return fmt.Errorf("kind %q is not a Kubernetes kind", t.Kind)
	}
	if len(t.Name) > 253 || !namePattern.MatchString(t.Name) {
		return fmt.Errorf("name %q is not a DNS subdomain", t.Name)
	}
	return t.Authority.validate()
}

func (a StopAuthority) validate() error {
	if a != StopByOwner && a != StopByPlatformTeam {
		return fmt.Errorf("authority %q is neither %s nor %s", a, StopByOwner, StopByPlatformTeam)
	}
	return nil
}

func validStopper(person, email string, at int64) error {
	if !subjectPattern.MatchString(person) {
		return fmt.Errorf("person %q is not a WorkOS user id", person)
	}
	if err := validEmail(email); err != nil {
		return err
	}
	// 9999-12-31, the last time that a Timestamp and RFC 3339 have.
	if at < 1 || at > 253402300799 {
		return fmt.Errorf("time %d is no time", at)
	}
	return nil
}

// Validate checks each field of the stop.
func (s Stop) Validate() error {
	if err := s.StopTarget.Validate(); err != nil {
		return err
	}
	if err := ValidStopReason(s.Reason); err != nil {
		return err
	}
	return validStopper(s.Person, s.Email, s.Time)
}

// Validate checks each field of the lift. It does not check that the person may
// lift the stop, which Allowed says: the broker refuses such a lift alone, and
// not the record that holds it.
func (l StopLift) Validate() error {
	if err := l.StopTarget.Validate(); err != nil {
		return err
	}
	if err := l.LifterAuthority.validate(); err != nil {
		return err
	}
	return validStopper(l.Person, l.Email, l.Time)
}

// ValidStopReason checks why a person stopped something: 1 to MaxStopReason
// characters of UTF-8 on one line, with no space at either end.
func ValidStopReason(s string) error {
	if strings.TrimSpace(s) != s || s == "" {
		return errors.New("the reason of a stop is empty, or has a space at an end")
	}
	return validText("the reason of a stop", s, MaxStopReason, false)
}

// ValidStops checks the stops and the lifts of an owner change of the project:
// each valid, sorted by StopTarget.String and without repeats, none in both, a
// stop of everything for the project itself, and at most MaxStops stops of apps
// for each authority. The stops of the whole project do not count, so one always
// fits.
func ValidStops(project string, stops []Stop, lifts []StopLift) error {
	seen, count := map[StopTarget]bool{}, map[StopAuthority]int{}
	check := func(i int, t, last StopTarget, err error) error {
		switch {
		case err != nil:
			return err
		case t.Kind == KindProject && t.Name != project:
			return fmt.Errorf("%s is not for the project of the record, %s", t, project)
		case i > 0 && last.String() >= t.String():
			return errors.New("not sorted without repeats")
		case seen[t]:
			return fmt.Errorf("%s is both stopped and lifted", t)
		}
		seen[t] = true
		return nil
	}
	var last StopTarget
	for i, s := range stops {
		if err := check(i, s.StopTarget, last, s.Validate()); err != nil {
			return fmt.Errorf("stops: %w", err)
		}
		last = s.StopTarget
		if s.Kind == KindProject {
			continue
		}
		if count[s.Authority]++; count[s.Authority] > MaxStops {
			return fmt.Errorf("stops: more than %d of apps by %s", MaxStops, s.Authority)
		}
	}
	if len(lifts) > MaxStopLifts {
		return fmt.Errorf("stop lifts: %d, more than %d", len(lifts), MaxStopLifts)
	}
	for i, l := range lifts {
		if err := check(i, l.StopTarget, last, l.Validate()); err != nil {
			return fmt.Errorf("stop lifts: %w", err)
		}
		last = l.StopTarget
	}
	return nil
}

// SortStops returns the stops as an owner change carries them, sorted by
// StopTarget.String.
func SortStops(list []Stop) []Stop {
	return slices.SortedFunc(slices.Values(list), func(a, b Stop) int { return strings.Compare(a.String(), b.String()) })
}

// SortStopLifts returns the lifts as an owner change carries them, sorted by
// StopTarget.String.
func SortStopLifts(list []StopLift) []StopLift {
	return slices.SortedFunc(slices.Values(list), func(a, b StopLift) int { return strings.Compare(a.String(), b.String()) })
}

var stopAuthorities = map[StopAuthority]delegationv1.StopAuthority{
	StopByOwner:        delegationv1.StopAuthority_STOP_AUTHORITY_OWNER,
	StopByPlatformTeam: delegationv1.StopAuthority_STOP_AUTHORITY_PLATFORM_TEAM,
}

// Proto returns the authority as the proto enum that documents it.
func (a StopAuthority) Proto() delegationv1.StopAuthority { return stopAuthorities[a] }

// StopAuthorityFromProto returns the authority of the proto enum, or an empty one,
// which is not valid.
func StopAuthorityFromProto(m delegationv1.StopAuthority) StopAuthority {
	for a, p := range stopAuthorities {
		if p == m {
			return a
		}
	}
	return ""
}

func stopTime(at int64) *timestamppb.Timestamp { return timestamppb.New(time.Unix(at, 0)) }

// Proto returns the stop as the proto message that documents it.
func (s Stop) Proto() *delegationv1.Stop {
	return &delegationv1.Stop{
		Kind: s.Kind, Name: s.Name, Authority: s.Authority.Proto(), Reason: s.Reason,
		Person: s.Person, Email: s.Email, StopTime: stopTime(s.Time),
	}
}

// Proto returns the lift as the proto message that documents it.
func (l StopLift) Proto() *delegationv1.StopLift {
	return &delegationv1.StopLift{
		Kind: l.Kind, Name: l.Name, Authority: l.Authority.Proto(), LifterAuthority: l.LifterAuthority.Proto(),
		Person: l.Person, Email: l.Email, LiftTime: stopTime(l.Time),
	}
}

// StopsProto returns the stops as proto messages.
func StopsProto(list []Stop) []*delegationv1.Stop {
	var out []*delegationv1.Stop
	for _, s := range list {
		out = append(out, s.Proto())
	}
	return out
}

// StopsFromProto returns the stops of proto messages. It does not validate them.
func StopsFromProto(list []*delegationv1.Stop) []Stop {
	var out []Stop
	for _, m := range list {
		out = append(out, Stop{
			StopTarget: StopTarget{Kind: m.GetKind(), Name: m.GetName(), Authority: StopAuthorityFromProto(m.GetAuthority())},
			Reason:     m.GetReason(), Person: m.GetPerson(), Email: m.GetEmail(), Time: m.GetStopTime().GetSeconds(),
		})
	}
	return out
}

// StopLiftsProto returns the lifts as proto messages.
func StopLiftsProto(list []StopLift) []*delegationv1.StopLift {
	var out []*delegationv1.StopLift
	for _, l := range list {
		out = append(out, l.Proto())
	}
	return out
}

// StopLiftsFromProto returns the lifts of proto messages. It does not validate
// them.
func StopLiftsFromProto(list []*delegationv1.StopLift) []StopLift {
	var out []StopLift
	for _, m := range list {
		out = append(out, StopLift{
			StopTarget:      StopTarget{Kind: m.GetKind(), Name: m.GetName(), Authority: StopAuthorityFromProto(m.GetAuthority())},
			LifterAuthority: StopAuthorityFromProto(m.GetLifterAuthority()),
			Person:          m.GetPerson(), Email: m.GetEmail(), Time: m.GetLiftTime().GetSeconds(),
		})
	}
	return out
}
