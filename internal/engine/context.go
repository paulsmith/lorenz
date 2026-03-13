package engine

import "sync"

// Context is a thread-safe key-value store for pipeline state.
type Context struct {
	mu     sync.RWMutex
	values map[string]string
}

// NewContext creates an empty Context.
func NewContext() *Context {
	return &Context{values: map[string]string{}}
}

// Set stores a value.
func (c *Context) Set(key, value string) {
	c.mu.Lock()
	c.values[key] = value
	c.mu.Unlock()
}

// Get retrieves a value. Returns ("", false) if not found.
func (c *Context) Get(key string) (string, bool) {
	c.mu.RLock()
	v, ok := c.values[key]
	c.mu.RUnlock()
	return v, ok
}

// GetDefault retrieves a value with a fallback.
func (c *Context) GetDefault(key, defaultVal string) string {
	if v, ok := c.Get(key); ok {
		return v
	}
	return defaultVal
}

// Snapshot returns a copy of all values.
func (c *Context) Snapshot() map[string]string {
	c.mu.RLock()
	cp := make(map[string]string, len(c.values))
	for k, v := range c.values {
		cp[k] = v
	}
	c.mu.RUnlock()
	return cp
}

// ApplyUpdates merges updates into the context.
func (c *Context) ApplyUpdates(updates map[string]string) {
	c.mu.Lock()
	for k, v := range updates {
		c.values[k] = v
	}
	c.mu.Unlock()
}
