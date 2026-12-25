// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"fmt"
	"strings"
	"testing"
)

func target(kind, name string, by StopAuthority) StopTarget {
	return StopTarget{Kind: kind, Name: name, Authority: by}
}

func aStop(kind, name string, by StopAuthority) Stop {
	return Stop{StopTarget: target(kind, name, by), Reason: "It loops.", Person: "user_01ABC", Email: "ann@example.com", Time: 1766679665}
}

func aLift(kind, name string, by, lifter StopAuthority) StopLift {
	return StopLift{StopTarget: target(kind, name, by), LifterAuthority: lifter, Person: "user_01ABC", Email: "ann@example.com", Time: 1766679665}
}

func TestStopValidate(t *testing.T) {
	for _, s := range []Stop{
		aStop("Agent", "support", StopByOwner),
		aStop("Workload", "web.v2", StopByPlatformTeam),
		{StopTarget: target("Agent", "a", StopByOwner), Reason: strings.Repeat("é", MaxStopReason), Person: "user_1", Email: "a@b", Time: 1},
	} {
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for name, change := range map[string]func(*Stop){
		"no kind":             func(s *Stop) { s.Kind = "" },
		"a plural name":       func(s *Stop) { s.Kind = "agents" },
		"no name":             func(s *Stop) { s.Name = "" },
		"a name with a slash": func(s *Stop) { s.Name = "a/b" },
		"no authority":        func(s *Stop) { s.Authority = "" },
		"another authority":   func(s *Stop) { s.Authority = "editor" },
		"no reason":           func(s *Stop) { s.Reason = "" },
		"a blank reason":      func(s *Stop) { s.Reason = " " },
		"two lines":           func(s *Stop) { s.Reason = "a\nb" },
		"a long reason":       func(s *Stop) { s.Reason = strings.Repeat("a", MaxStopReason+1) },
		"no person":           func(s *Stop) { s.Person = "" },
		"no email":            func(s *Stop) { s.Email = "" },
		"upper case":          func(s *Stop) { s.Email = "Ann@example.com" },
		"no time":             func(s *Stop) { s.Time = 0 },
		"a time too late":     func(s *Stop) { s.Time = 1 << 40 },
	} {
		s := aStop("Agent", "support", StopByOwner)
		change(&s)
		if s.Validate() == nil {
			t.Errorf("%s: %+v is valid", name, s)
		}
	}
	l := aLift("Agent", "support", StopByOwner, "")
	if l.Validate() == nil {
		t.Error("a lift by nobody's right is valid")
	}
}

func TestLiftAllowed(t *testing.T) {
	for _, tc := range []struct {
		of, lifter StopAuthority
		want       bool
	}{
		{StopByOwner, StopByOwner, true},
		{StopByOwner, StopByPlatformTeam, true},
		{StopByPlatformTeam, StopByPlatformTeam, true},
		{StopByPlatformTeam, StopByOwner, false},
	} {
		if got := aLift("Agent", "a", tc.of, tc.lifter).Allowed(); got != tc.want {
			t.Errorf("%s lifts a stop of %s: %v", tc.lifter, tc.of, got)
		}
	}
}

func TestValidStops(t *testing.T) {
	many := func(n int, by StopAuthority) []Stop {
		var out []Stop
		for i := range n {
			out = append(out, aStop("Agent", fmt.Sprintf("a%03d", i), by))
		}
		return out
	}
	// The most there can be, of apps and of everything, by both.
	full := SortStops(append(append(many(MaxStops, StopByOwner), many(MaxStops, StopByPlatformTeam)...),
		aStop(KindProject, "shop", StopByOwner), aStop(KindProject, "shop", StopByPlatformTeam)))
	if err := ValidStops("shop", full, nil); err != nil {
		t.Error(err)
	}
	var lifts []StopLift
	for _, s := range full {
		lifts = append(lifts, aLift(s.Kind, s.Name, s.Authority, StopByOwner))
	}
	if err := ValidStops("shop", nil, SortStopLifts(lifts)); err != nil {
		t.Error(err)
	}
	a, b := aStop("Agent", "a", StopByOwner), aStop("Agent", "b", StopByOwner)
	for name, tc := range map[string]struct {
		stops []Stop
		lifts []StopLift
	}{
		"unsorted":             {stops: []Stop{b, a}},
		"twice":                {stops: []Stop{a, a}},
		"unsorted lifts":       {lifts: []StopLift{aLift("Agent", "b", StopByOwner, StopByOwner), aLift("Agent", "a", StopByOwner, StopByOwner)}},
		"stopped and lifted":   {stops: []Stop{a}, lifts: []StopLift{aLift("Agent", "a", StopByOwner, StopByOwner)}},
		"another project":      {stops: []Stop{aStop(KindProject, "other", StopByOwner)}},
		"lift another project": {lifts: []StopLift{aLift(KindProject, "other", StopByOwner, StopByOwner)}},
		"too many":             {stops: many(MaxStops+1, StopByOwner)},
		"too many lifts":       {lifts: append(SortStopLifts(lifts), aLift("Workload", "z", StopByOwner, StopByOwner))},
	} {
		if ValidStops("shop", tc.stops, tc.lifts) == nil {
			t.Errorf("%s is valid", name)
		}
	}
	// One app can have a stop of each, and one of them lifted.
	if err := ValidStops("shop", []Stop{a}, []StopLift{aLift("Agent", "a", StopByPlatformTeam, StopByPlatformTeam)}); err != nil {
		t.Error(err)
	}
}
