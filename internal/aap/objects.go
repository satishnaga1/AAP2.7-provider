package aap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strconv"
)

// ErrNoMatch means that no object has the given name.
var ErrNoMatch = errors.New("no match")

// Discover finds the API paths. Later calls do nothing.
func (c *Client) Discover(ctx context.Context) error { return c.discover(ctx) }

// Call makes a request to a path below the gateway or controller API.
func (c *Client) Call(ctx context.Context, gateway bool, method, path string, q url.Values, in, out any) error {
	if err := c.discover(ctx); err != nil {
		return err
	}
	base := c.base
	if gateway {
		base = c.gateway
	}
	return c.do(ctx, method, base+path, q, in, out)
}

// List returns every item of a controller collection.
func (c *Client) List(ctx context.Context, path string) ([]map[string]any, error) {
	var all []map[string]any
	for page := 1; ; page++ {
		var res struct {
			Next    *string          `json:"next"`
			Results []map[string]any `json:"results"`
		}
		q := url.Values{"page_size": {"200"}, "page": {strconv.Itoa(page)}, "order_by": {"id"}}
		if err := c.Call(ctx, false, http.MethodGet, path, q, nil, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Results...)
		if res.Next == nil || len(res.Results) == 0 {
			return all, nil
		}
	}
}

// Find returns the ID of the only object with this name in a controller
// collection. The error wraps ErrNoMatch when there is none.
func (c *Client) Find(ctx context.Context, collection, name string, filter url.Values) (int64, error) {
	q := url.Values{"name": {name}}
	maps.Copy(q, filter)
	var res struct {
		Count   int              `json:"count"`
		Results []map[string]any `json:"results"`
	}
	if err := c.Call(ctx, false, http.MethodGet, collection+"/", q, nil, &res); err != nil {
		return 0, err
	}
	switch {
	case res.Count == 0 || len(res.Results) == 0:
		return 0, fmt.Errorf("nothing named %q in %s is visible to this token: %w", name, collection, ErrNoMatch)
	case res.Count > 1:
		return 0, fmt.Errorf("%d objects in %s are named %q; set organization to choose one", res.Count, collection, name)
	}
	return ID(res.Results[0]["id"]), nil
}

// ID converts a decoded JSON number to an ID. Anything else gives 0.
func ID(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64() //nolint:errcheck // 0 is never a valid ID.
		return i
	}
	return 0
}
