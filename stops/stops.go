// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package stops reads what is stopped in the projects of a cluster, and says
// whether an app or an agent is stopped, by whom and why.
//
// A cluster holds two lists. An owner of a project and the platform team make
// stops in the Holos console, which the platform broker brings to the annotation
// Annotation of the project's namespace. The platform team also keeps a list in
// the platform's Git repository, which Argo CD syncs to one ConfigMap. What is on
// either list is stopped.
//
// A Reader watches both. A controller that runs apps or agents asks it before it
// starts or wakes one, and listens for changes to pause what a new stop names.
package stops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// Annotation is the annotation of a project's namespace that holds the stops
	// made in the console, as Format writes them.
	Annotation = "holos.run/stops"

	// ListKey is the key of the ConfigMap of the platform's Git repository that
	// holds its stops, as ParseList reads them.
	ListKey = "stops.json"

	// KindProject is the Kind of a stop of everything in a project, whose Name is
	// then the project's.
	KindProject = "Project"
)

// Authority says whose stop one is.
type Authority string

const (
	// Owner is an owner of the project.
	Owner Authority = "owner"
	// PlatformTeam is the platform team, whose stops no owner lifts.
	PlatformTeam Authority = "platform-team"
)

// Source says which list a stop is on.
type Source string

const (
	// Console is the list of the stops that people make in the console.
	Console Source = "console"
	// Git is the list in the platform's Git repository. A stop on it is lifted
	// there alone.
	Git Source = "git"
)

// Stop is one stop.
type Stop struct {
	// Kind and Name are those of the object that is stopped, whether or not it
	// exists, or KindProject and the project's name.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Authority is whose stop it is.
	Authority Authority `json:"authority,omitempty"`
	// Reason is why.
	Reason string `json:"reason"`
	// Person is who made it: their ID in the console, or in Git a name as the
	// platform team wrote it. Email is their address, where it is known.
	Person string `json:"person"`
	Email  string `json:"email,omitempty"`
	// Time is when they made it.
	Time time.Time `json:"time"`
	// Source is the list that the stop is on. It is not written.
	Source Source `json:"-"`
}

// Covers reports whether the stop stops the object of the kind and the name.
func (s Stop) Covers(kind, name string) bool {
	return s.Kind == KindProject || s.Kind == kind && s.Name == name
}

// Same reports whether both are the stop of one thing, by one authority, on one
// list.
func (s Stop) Same(o Stop) bool {
	return s.Kind == o.Kind && s.Name == o.Name && s.Authority == o.Authority && s.Source == o.Source
}

// String says in a sentence or two who stopped it, when, why, and who can lift
// the stop. It is for the people of the project.
func (s Stop) String() string {
	what := s.Kind + " " + s.Name + " is"
	if s.Kind == KindProject {
		what = "All apps and agents of project " + s.Name + " are"
	}
	who, ask := "An owner of the project", "An owner of the project or the platform team can lift the stop."
	if s.Authority != Owner {
		who, ask = "The platform team", "Only the platform team can lift the stop."
	}
	if s.Source == Git {
		ask = "Only the platform team can lift the stop, in its Git repository."
	}
	if by := s.by(); by != "" {
		who += " (" + by + ")"
	}
	return fmt.Sprintf("%s stopped. %s did it on %s: %s %s", what, who, s.Time.UTC().Format("2006-01-02 15:04 MST"), sentence(s.Reason), ask)
}

func (s Stop) by() string {
	if s.Email != "" || s.Source == Console {
		return s.Email
	}
	return s.Person
}

// sentence ends s with a full stop, unless it ends with a mark of its own.
func sentence(s string) string {
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
}

// Format returns one stop as an entry of the annotation: JSON on one line.
func (s Stop) Format() (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	s.Time = s.Time.UTC().Truncate(time.Second)
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

func (s Stop) validate() error {
	switch {
	case s.Kind == "" || s.Name == "":
		return errors.New("a stop has no kind or no name")
	case s.Reason == "" || s.Person == "" || s.Time.IsZero():
		return fmt.Errorf("the stop of %s %s does not say who, when and why", s.Kind, s.Name)
	}
	return nil
}

// Join returns the entries, each as Stop.Format returned it, as the value of the
// annotation. It is empty for none.
func Join(entries []string) string {
	if len(entries) == 0 {
		return ""
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// Parse reads the value of the annotation of a project's namespace. An empty one
// has no stops.
func Parse(project, value string) ([]Stop, error) {
	if value == "" {
		return nil, nil
	}
	var list []Stop
	if err := json.Unmarshal([]byte(value), &list); err != nil {
		return nil, fmt.Errorf("the annotation %s: %w", Annotation, err)
	}
	if err := check(project, list, Console); err != nil {
		return nil, fmt.Errorf("the annotation %s: %w", Annotation, err)
	}
	return list, nil
}

// ParseList reads the list of the platform's Git repository, the value of ListKey:
// a JSON object whose field projects has the stops of each project by its name. It
// has to be there, also when nothing is stopped, so that a list that got lost is
// not read as an empty one.
func ParseList(value []byte) (map[string][]Stop, error) {
	var f struct {
		Projects map[string][]Stop `json:"projects"`
	}
	if err := json.Unmarshal(value, &f); err != nil {
		return nil, fmt.Errorf("the list of stops in Git: %w", err)
	}
	if f.Projects == nil {
		return nil, errors.New("the list of stops in Git has no field projects")
	}
	for project, list := range f.Projects {
		if err := check(project, list, Git); err != nil {
			return nil, fmt.Errorf("the list of stops in Git, project %s: %w", project, err)
		}
	}
	return f.Projects, nil
}

// check sets the source of each stop of a list, and checks it.
func check(project string, list []Stop, source Source) error {
	for i := range list {
		s := &list[i]
		if err := s.validate(); err != nil {
			return err
		}
		if s.Kind == KindProject && s.Name != project {
			return fmt.Errorf("it stops all of project %s", s.Name)
		}
		s.Source, s.Time = source, s.Time.UTC()
		if source == Git {
			s.Authority = PlatformTeam
		}
	}
	return nil
}

// sorted returns the stops with the strongest first: those of Git, then those of
// the platform team, and of each the ones of the whole project first.
func sorted(list []Stop) []Stop {
	rank := func(s Stop) int {
		n := 0
		if s.Source != Git {
			n += 4
		}
		if s.Authority == Owner {
			n += 2
		}
		if s.Kind != KindProject {
			n++
		}
		return n
	}
	return slices.SortedStableFunc(slices.Values(list), func(a, b Stop) int { return rank(a) - rank(b) })
}
