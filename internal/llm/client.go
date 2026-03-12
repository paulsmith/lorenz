package llm

import (
	"context"
	"iter"
)

// Provider is the interface each adapter implements.
type Provider interface {
	Name() string
	Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent]
}

// StreamFunc is the signature for the stream dispatch chain.
type StreamFunc func(ctx context.Context, req *Request) iter.Seq[StreamEvent]

// Middleware wraps the stream dispatch.
type Middleware func(ctx context.Context, req *Request, next StreamFunc) iter.Seq[StreamEvent]

// Client routes requests to provider adapters through a middleware chain.
type Client struct {
	providers       map[string]Provider
	defaultProvider string
	middleware      []Middleware
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithProvider registers a provider adapter.
func WithProvider(name string, p Provider) ClientOption {
	return func(c *Client) {
		c.providers[name] = p
	}
}

// WithDefaultProvider sets the default provider name.
func WithDefaultProvider(name string) ClientOption {
	return func(c *Client) {
		c.defaultProvider = name
	}
}

// WithMiddleware appends middleware to the chain.
func WithMiddleware(m ...Middleware) ClientOption {
	return func(c *Client) {
		c.middleware = append(c.middleware, m...)
	}
}

// NewClient creates a Client with the given options.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{
		providers: make(map[string]Provider),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Stream dispatches a request through middleware to the resolved provider.
func (c *Client) Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent] {
	provider, err := c.resolveProvider(req.Provider)
	if err != nil {
		return func(yield func(StreamEvent) bool) {
			yield(StreamEvent{Type: EventError, Error: err})
		}
	}

	// Build the dispatch chain: innermost is the provider, wrapped by middleware
	var dispatch StreamFunc = provider.Stream

	// Apply middleware in reverse order so first registered runs first on request
	for i := len(c.middleware) - 1; i >= 0; i-- {
		mw := c.middleware[i]
		next := dispatch
		dispatch = func(ctx context.Context, req *Request) iter.Seq[StreamEvent] {
			return mw(ctx, req, next)
		}
	}

	return dispatch(ctx, req)
}

// Complete sends a request and blocks until the full response is available.
func (c *Client) Complete(ctx context.Context, req *Request) (*Response, error) {
	var acc StreamAccumulator
	for event := range c.Stream(ctx, req) {
		if event.Type == EventError {
			return nil, event.Error
		}
		acc.Process(event)
	}
	return acc.Response(), nil
}

func (c *Client) resolveProvider(name string) (Provider, error) {
	if name == "" {
		name = c.defaultProvider
	}
	if name == "" {
		return nil, &Error{
			Code:    ErrConfiguration,
			Message: "no provider specified and no default configured",
		}
	}
	p, ok := c.providers[name]
	if !ok {
		return nil, &Error{
			Code:    ErrConfiguration,
			Message: "unknown provider: " + name,
		}
	}
	return p, nil
}
