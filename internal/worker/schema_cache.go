package worker

import (
	"context"
	"sync"
)

// schemaCache holds the latest successful schema per model id.
//
// The worker's get_schema takes the same lock as a build, so asking it for a schema
// stalls behind a running render. The preset routes only need a schema to find a model's
// directory and field shape, so they read this copy instead of queueing behind the build.
//
// Anything that can change a schema clears the whole cache: schemas are cheap to
// refetch and a stale one is worse than a slow one. gen counts clears so a fetch that
// began before one cannot store its (possibly stale) answer after it.
type schemaCache struct {
	mu      sync.Mutex
	gen     uint64
	schemas map[string]*SchemaResponse
}

func (c *schemaCache) get(modelID string) (*SchemaResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.schemas[modelID]
	return s, ok
}

// generation returns the value to hand to put for a fetch that starts now.
func (c *schemaCache) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// put stores s unless the cache was cleared since gen was read.
func (c *schemaCache) put(modelID string, s *SchemaResponse, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if c.schemas == nil {
		c.schemas = map[string]*SchemaResponse{}
	}
	c.schemas[modelID] = s
}

func (c *schemaCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.schemas = nil
}

// CachedSchema returns modelID's schema from the cache, fetching it from the worker only
// on a miss. It never waits on a running build when the schema was seen before.
//
// The result is a shallow copy: callers may reassign its top-level fields (including
// Model), but must treat the Fields slice and Defaults map as read-only because the cache
// shares them.
func (m *Manager) CachedSchema(ctx context.Context, modelID string) (*SchemaResponse, error) {
	if s, ok := m.schemas.get(modelID); ok {
		cp := *s
		return &cp, nil
	}
	return m.GetSchema(ctx, modelID)
}

// InvalidateSchemas drops every cached schema. Call it when a model's source may have changed.
func (m *Manager) InvalidateSchemas() {
	m.schemas.clear()
}
