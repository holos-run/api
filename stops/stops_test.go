// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package stops

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

var at = time.Date(2026, 12, 25, 16, 21, 5, 0, time.UTC)

func stop(kind, name string, by Authority) Stop {
	return Stop{Kind: kind, Name: name, Authority: by, Reason: `It says "<b>no</b>", twice`, Person: "user_01ABC", Email: "ann@example.com", Time: at}
}

func value(t *testing.T, list ...Stop) string {
	t.Helper()
	var entries []string
	for _, s := range list {
		e, err := s.Format()
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	return Join(entries)
}

func TestAnnotationRoundTrip(t *testing.T) {
	in := []Stop{stop("Agent", "support", Owner), stop(KindProject, "shop", PlatformTeam)}
	v := value(t, in...)
	if strings.Contains(v, "\n") || strings.Contains(v, `\u003c`) {
		t.Errorf("the value is %s", v)
	}
	got, err := Parse("shop", v)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in {
		in[i].Source = Console
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("Parse = %+v, want %+v", got, in)
	}
	if got, err := Parse("shop", ""); got != nil || err != nil {
		t.Fatalf("Parse of nothing = %v, %v", got, err)
	}
	if v := value(t); v != "" {
		t.Fatalf("no stops are %q", v)
	}
	for _, bad := range []string{"{}", "[{}]", "x", `[{"kind":"Agent","name":"a"}]`, value(t, stop(KindProject, "other", Owner))} {
		if got, err := Parse("shop", bad); err == nil {
			t.Errorf("Parse(%s) = %v", bad, got)
		}
	}
}

func TestParseList(t *testing.T) {
	got, err := ParseList([]byte(`{"projects": {"shop": [
		{"kind": "Agent", "name": "support", "authority": "owner", "reason": "It loops.", "person": "Ann", "time": "2026-12-25T08:21:05-08:00", "later": 1}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Stop{Kind: "Agent", Name: "support", Authority: PlatformTeam, Reason: "It loops.", Person: "Ann", Time: at, Source: Git}
	if !reflect.DeepEqual(got["shop"], []Stop{want}) {
		t.Fatalf("ParseList = %+v", got)
	}
	if got, err := ParseList([]byte(`{"projects": {}}`)); err != nil || got == nil {
		t.Fatalf("an empty list = %v, %v", got, err)
	}
	for _, bad := range []string{"", "{}", `{"projects": null}`, "[]", `{"projects": {"shop": [{"kind": "Agent"}]}}`} {
		if got, err := ParseList([]byte(bad)); err == nil {
			t.Errorf("ParseList(%s) = %v", bad, got)
		}
	}
}

func TestString(t *testing.T) {
	s := stop("Agent", "support", Owner)
	s.Source = Console
	if got, want := s.String(), `Agent support is stopped. An owner of the project (ann@example.com) did it on 2026-12-25 16:21 UTC: It says "<b>no</b>", twice. An owner of the project or the platform team can lift the stop.`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	s = Stop{Kind: KindProject, Name: "shop", Authority: PlatformTeam, Reason: "Why?", Person: "Ann", Time: at, Source: Git}
	if got, want := s.String(), "All apps and agents of project shop are stopped. The platform team (Ann) did it on 2026-12-25 16:21 UTC: Why? Only the platform team can lift the stop, in its Git repository."; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

type world struct {
	t       *testing.T
	client  *fake.Clientset
	r       *Reader
	mu      sync.Mutex
	changes map[string]int
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, client: fake.NewClientset(), changes: map[string]int{}}
	w.r = NewReader(w.client, "platform", "stops", nil)
	w.r.OnChange(func(p string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.changes[p]++
	})
	return w
}

func (w *world) start() {
	if err := w.r.Start(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) namespace(name, annotation string) {
	w.t.Helper()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if annotation != "" {
		ns.Annotations = map[string]string{Annotation: annotation}
	}
	c := w.client.CoreV1().Namespaces()
	if _, err := c.Update(w.t.Context(), ns, metav1.UpdateOptions{}); err == nil {
		return
	}
	if _, err := c.Create(w.t.Context(), ns, metav1.CreateOptions{}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) list(name, v string) {
	w.t.Helper()
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "platform"}, Data: map[string]string{ListKey: v}}
	c := w.client.CoreV1().ConfigMaps("platform")
	if _, err := c.Update(w.t.Context(), cm, metav1.UpdateOptions{}); err == nil {
		return
	}
	if _, err := c.Create(w.t.Context(), cm, metav1.CreateOptions{}); err != nil {
		w.t.Fatal(err)
	}
}

// want waits until the Agent support of project shop has n stops, and err.
func (w *world) want(n int, err error) []Stop {
	w.t.Helper()
	var got []Stop
	var e error
	for range 200 {
		got, e = w.r.Stopped("shop", "Agent", "support")
		if len(got) == n && errors.Is(e, err) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.t.Fatalf("Stopped = %v, %v, want %d and %v", got, e, n, err)
	return nil
}

const gitStop = `{"projects": {"shop": [{"kind": "Project", "name": "shop", "reason": "It leaks.", "person": "Ann", "time": "2026-12-25T16:21:05Z"}]}}`

func TestReader(t *testing.T) {
	w := newWorld(t)
	w.want(0, ErrUnknown)
	w.start()
	w.namespace("shop", "")
	// Another ConfigMap is not the list.
	w.list("other", `{"projects": {}}`)
	time.Sleep(100 * time.Millisecond)
	w.want(0, ErrUnknown)
	w.list("stops", `{"projects": {}}`)
	w.want(0, nil)

	// Each list stops, and the stop of Git comes first.
	w.namespace("shop", value(t, stop("Agent", "support", Owner), stop("Agent", "other", Owner), stop("Agent", "support", PlatformTeam), stop("Workload", "support", Owner)))
	if got := w.want(2, nil); got[0].Authority != PlatformTeam || got[1].Authority != Owner {
		t.Errorf("Stopped = %v", got)
	}
	w.list("stops", gitStop)
	if got := w.want(3, nil); got[0].Source != Git {
		t.Errorf("Stopped = %v", got)
	}
	if all, err := w.r.Stops("shop"); len(all) != 5 || err != nil {
		t.Errorf("Stops = %v, %v", all, err)
	}

	// What cannot be read changes nothing.
	w.list("stops", `{"projects`)
	w.namespace("shop", "x")
	time.Sleep(100 * time.Millisecond)
	w.want(3, nil)
	if err := w.client.CoreV1().ConfigMaps("platform").Delete(t.Context(), "stops", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	w.want(3, nil)

	// A lift is one list at a time.
	w.namespace("shop", "")
	w.want(1, nil)
	w.list("stops", `{"projects": {}}`)
	w.want(0, nil)
	w.mu.Lock()
	n := w.changes["shop"]
	w.mu.Unlock()
	if n != 4 {
		t.Errorf("%d changes, want 4", n)
	}

	// A project that is gone, or not seen yet, may not start.
	if err := w.client.CoreV1().Namespaces().Delete(t.Context(), "shop", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	w.want(0, ErrUnknown)
}

// After a start, a project whose value cannot be read is unknown, and the others
// are not. A stop that one list has holds although the other is not read.
func TestReaderStart(t *testing.T) {
	w := newWorld(t)
	w.namespace("shop", "x")
	w.namespace("fine", value(t, stop("Agent", "support", Owner)))
	w.start()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := w.r.WaitForRead(ctx); !errors.Is(err, ErrUnknown) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitForRead with no list = %v", err)
	}
	if got, err := w.r.Stopped("fine", "Agent", "support"); len(got) != 1 || err != nil {
		t.Errorf("Stopped = %v, %v", got, err)
	}
	w.list("stops", `{"projects": {}}`)
	if err := w.r.WaitForRead(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.want(0, ErrUnknown)
	if got, err := w.r.Stopped("fine", "Agent", "other"); len(got) != 0 || err != nil {
		t.Errorf("Stopped = %v, %v", got, err)
	}
	w.list("stops", gitStop)
	w.want(1, nil)
}
