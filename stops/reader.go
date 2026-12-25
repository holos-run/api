// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package stops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	informers "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

// ErrUnknown says that the Reader does not know whether something is stopped,
// since it has not read one of the lists yet. A controller starts nothing then,
// and asks again.
var ErrUnknown = errors.New("the stops of the cluster are not read yet")

// Reader holds the stops of the projects of a cluster, and keeps them up to date.
//
// It keeps the last answer while the cluster cannot be read, when a list has a
// value that it cannot read, and when the ConfigMap is gone. Until it has read
// both lists once, it knows of no app that it is not stopped.
//
// Its ServiceAccount has to list and watch the namespaces of the cluster, and get,
// list and watch the one ConfigMap.
type Reader struct {
	client          kubernetes.Interface
	namespace, name string
	log             *slog.Logger

	mu sync.Mutex
	// projects are the stops of the console by project, with an entry for each
	// namespace. One is unread when its first value cannot be read.
	projects map[string]project
	// list are the stops of Git by project, or nil until they are read.
	list map[string][]Stop
	// synced is whether each namespace that was there at the start is in
	// projects.
	synced   func() bool
	onChange []func(project string)
}

type project struct {
	read  bool
	stops []Stop
}

// NewReader returns a Reader of the cluster of client, whose list of Git is the
// ConfigMap name in namespace. log may be nil.
func NewReader(client kubernetes.Interface, namespace, name string, log *slog.Logger) *Reader {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reader{client: client, namespace: namespace, name: name, log: log, projects: map[string]project{}}
}

// OnChange has f called with the name of each project whose stops change, and of
// each that has some at the start. f must not block: it queues the project. Call
// OnChange before Start.
func (r *Reader) OnChange(f func(project string)) { r.onChange = append(r.onChange, f) }

// Start starts to read, until ctx ends. It does not wait: WaitForRead does.
func (r *Reader) Start(ctx context.Context) error {
	namespaces := informers.NewNamespaceInformer(r.client, 0, cache.Indexers{})
	list := informers.NewFilteredConfigMapInformer(r.client, r.namespace, 0, cache.Indexers{}, func(o *metav1.ListOptions) {
		o.FieldSelector = fields.OneTermEqualSelector("metadata.name", r.name).String()
	})
	reg, err := namespaces.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(o any) { r.setNamespace(o) },
		UpdateFunc: func(_, o any) { r.setNamespace(o) },
		DeleteFunc: func(o any) { r.deleteNamespace(o) },
	})
	if err != nil {
		return err
	}
	if _, err = list.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(o any) { r.setList(o) },
		UpdateFunc: func(_, o any) { r.setList(o) },
		DeleteFunc: func(any) {
			r.log.Error("the ConfigMap of the stops in Git is gone, so the last list that was read holds", "namespace", r.namespace, "name", r.name)
		},
	}); err != nil {
		return err
	}
	r.mu.Lock()
	r.synced = reg.HasSynced
	r.mu.Unlock()
	go namespaces.RunWithContext(ctx)
	go list.RunWithContext(ctx)
	return nil
}

// WaitForRead waits until the Reader has read both lists, or ctx ends.
func (r *Reader) WaitForRead(ctx context.Context) error {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for !r.Read() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", ErrUnknown, ctx.Err())
		case <-t.C:
		}
	}
	return nil
}

// Read reports whether the Reader has read both lists.
func (r *Reader) Read() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.read()
}

func (r *Reader) read() bool { return r.list != nil && r.synced != nil && r.synced() }

// Stopped returns the stops that hold for the object of the kind and the name in a
// project, the strongest first: those of Git, then those of the platform team. None,
// with no error, says that it may run. An error, which wraps ErrUnknown, says that
// nobody knows, so that it must not start; what runs already may go on.
func (r *Reader) Stopped(project, kind, name string) ([]Stop, error) {
	all, err := r.Stops(project)
	holds := slices.DeleteFunc(all, func(s Stop) bool { return !s.Covers(kind, name) })
	if len(holds) > 0 {
		return holds, nil
	}
	return nil, err
}

// Stops returns every stop of a project, as Stopped does. With an error, it returns
// the ones it knows.
func (r *Reader) Stops(project string) ([]Stop, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.projects[project]
	out := sorted(slices.Concat(r.list[project], p.stops))
	switch {
	case !r.read():
		return out, ErrUnknown
	case !p.read:
		// The namespace is newer than the last event, or its first value cannot
		// be read.
		return out, fmt.Errorf("project %s: %w", project, ErrUnknown)
	}
	return out, nil
}

func (r *Reader) setNamespace(o any) {
	ns, ok := o.(*corev1.Namespace)
	if !ok {
		return
	}
	stops, err := Parse(ns.Name, ns.Annotations[Annotation])
	r.mu.Lock()
	last := r.projects[ns.Name]
	next := project{read: true, stops: stops}
	if err != nil {
		next = last
	}
	r.projects[ns.Name] = next
	r.mu.Unlock()
	if err != nil {
		r.log.Error("the stops of a project cannot be read, so the last ones that were read hold", "project", ns.Name, "error", err)
	}
	if !reflect.DeepEqual(last.stops, next.stops) {
		r.changed(ns.Name)
	}
}

func (r *Reader) deleteNamespace(o any) {
	if d, ok := o.(cache.DeletedFinalStateUnknown); ok {
		o = d.Obj
	}
	if ns, ok := o.(*corev1.Namespace); ok {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.projects, ns.Name)
	}
}

func (r *Reader) setList(o any) {
	cm, ok := o.(*corev1.ConfigMap)
	if !ok || cm.Name != r.name || cm.Namespace != r.namespace {
		return
	}
	next, err := ParseList([]byte(cm.Data[ListKey]))
	if err != nil {
		r.log.Error("the list of stops in Git cannot be read, so the last one that was read holds", "namespace", cm.Namespace, "name", cm.Name, "error", err)
		return
	}
	r.mu.Lock()
	last := r.list
	r.list = next
	r.mu.Unlock()
	both := maps.Clone(next)
	maps.Copy(both, last)
	for _, p := range slices.Sorted(maps.Keys(both)) {
		if !slices.Equal(last[p], next[p]) {
			r.changed(p)
		}
	}
}

func (r *Reader) changed(project string) {
	for _, f := range r.onChange {
		f(project)
	}
}
