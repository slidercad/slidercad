package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// managerFor returns a manager whose requests handler answers, as if it were a running worker.
func managerFor(t *testing.T, handler http.HandlerFunc) *Manager {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	m := NewManager(nil)
	m.running = &process{baseURL: srv.URL}
	return m
}

func TestCachedSchemaFetchesOnceUntilInvalidated(t *testing.T) {
	var calls atomic.Int32
	m := managerFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"ok":true,"model":{"id":"lib/a","dir":"/d"},"defaults":{"x":1}}`))
	})
	ctx := context.Background()

	first, err := m.CachedSchema(ctx, "lib/a")
	if err != nil {
		t.Fatal(err)
	}
	// A caller attaching per-request data to its copy must not touch the cache.
	first.Model.Tags = []string{"scribble"}
	second, _ := m.CachedSchema(ctx, "lib/a")
	if calls.Load() != 1 {
		t.Fatalf("worker called %d times, want 1", calls.Load())
	}
	if len(second.Model.Tags) != 0 {
		t.Fatalf("cache shared a mutated Model: %+v", second.Model)
	}

	m.InvalidateSchemas()
	if _, err := m.CachedSchema(ctx, "lib/a"); err != nil || calls.Load() != 2 {
		t.Fatalf("after invalidate: err=%v calls=%d", err, calls.Load())
	}
}

func TestSchemaErrorsAreNotCached(t *testing.T) {
	var calls atomic.Int32
	m := managerFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"ok":false,"error":"SyntaxError"}`))
	})
	for range 2 {
		if s, err := m.CachedSchema(context.Background(), "lib/a"); err != nil || s.OK {
			t.Fatalf("schema = %+v err = %v", s, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("a failed schema was cached (%d calls)", calls.Load())
	}
}

func TestSchemaFetchStartedBeforeInvalidationIsNotCached(t *testing.T) {
	inFlight := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	m := managerFor(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(inFlight)
			<-release
			_, _ = w.Write([]byte(`{"ok":true,"defaults":{"old":1}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"defaults":{"new":1}}`))
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = m.GetSchema(context.Background(), "lib/a")
	}()
	<-inFlight
	m.InvalidateSchemas() // the model changed while the first fetch was running
	close(release)
	<-done

	got, err := m.CachedSchema(context.Background(), "lib/a")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Defaults["new"]; !ok {
		t.Fatalf("stale schema was cached: %+v", got.Defaults)
	}
}
