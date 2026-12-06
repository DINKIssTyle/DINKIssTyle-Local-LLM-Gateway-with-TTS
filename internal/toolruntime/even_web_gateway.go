package toolruntime

import (
	"context"
	"encoding/json"
	"fmt"
)

// EvenWebGatewayAccess provides request-scoped access to a user's DKST-Even-Web-Gateway instance.
type EvenWebGatewayAccess interface {
	Allowed(userID string) bool
	Execute(ctx context.Context, userID, toolName string, rawArgs json.RawMessage) (string, error)
}

var EvenWebGatewayToolNames = []string{
	"even_web_list_sites",
	"even_web_list_articles",
	"even_web_search_articles",
	"even_web_get_article",
	"even_web_mark_read",
	"even_web_refresh_site",
}

func isEvenWebGatewayTool(name string) bool {
	for _, n := range EvenWebGatewayToolNames {
		if n == name {
			return true
		}
	}
	return false
}

func evenWebGatewayToolAllowed(exec ExecutionContext, name string) bool {
	if !isEvenWebGatewayTool(name) {
		return true
	}
	return exec.EvenWebGateway != nil && exec.EvenWebGateway.Allowed(exec.UserID)
}

func registerEvenWebGatewayTools(r *Registry) {
	type spec struct {
		name        string
		description string
		required    []string
		properties  map[string]any
		meta        Metadata
	}
	str := func(description string) any { return map[string]any{"type": "string", "description": description} }
	integer := func(description string, minVal, maxVal int) any {
		m := map[string]any{"type": "integer", "description": description}
		if minVal > 0 {
			m["minimum"] = minVal
		}
		if maxVal > 0 {
			m["maximum"] = maxVal
		}
		return m
	}
	readOnly := Metadata{Category: "even_web_gateway", ReadOnly: true, ParallelSafe: true}
	sideEffect := Metadata{Category: "even_web_gateway", SideEffecting: true}

	specs := []spec{
		{
			name:        "even_web_list_sites",
			description: "List enabled sites and smart Collections registered in the user's connected DKST Even Web Gateway, including their IDs, kinds, and unread article counts.",
			properties:  map[string]any{},
			meta:        readOnly,
		},
		{
			name:        "even_web_list_articles",
			description: "List articles from the user's connected DKST Even Web Gateway ordered newest-first by collection time. Omit site_id to list unread articles across all enabled sites, or pass a site_id (including a Collection ID) for a specific source.",
			properties: map[string]any{
				"site_id":     integer("Optional site or Collection ID from even_web_list_sites. Omit for unified feed across all enabled sites.", 1, 0),
				"read_filter": map[string]any{"type": "string", "enum": []string{"unread", "read", "all"}, "description": "Read status filter for unified feed (default: unread). Ignored when site_id is set."},
				"hours":       integer("Optional lookback window in hours (e.g. 24 for last 24 hours) for unified feed.", 1, 8760),
				"limit":       integer("Maximum number of articles to return (default 15, max 30).", 1, 30),
				"offset":      integer("Pagination offset (default 0).", 0, 0),
			},
			meta: readOnly,
		},
		{
			name:        "even_web_search_articles",
			description: "Search parsed articles in the user's connected DKST Even Web Gateway by keyword across titles, summaries, and full article text.",
			required:    []string{"query"},
			properties: map[string]any{
				"query":       str("Search keywords"),
				"site_id":     integer("Optional site ID to restrict search to one site.", 1, 0),
				"read_filter": map[string]any{"type": "string", "enum": []string{"unread", "read", "all"}, "description": "Optional read status filter (default: all)."},
				"limit":       integer("Maximum number of results to return (default 10, max 20).", 1, 20),
			},
			meta: readOnly,
		},
		{
			name:        "even_web_get_article",
			description: "Read the full extracted body and any cached AI summary/translation of an article from DKST Even Web Gateway by article_id.",
			required:    []string{"article_id"},
			properties: map[string]any{
				"article_id":    integer("Article ID returned by even_web_list_articles or even_web_search_articles.", 1, 0),
				"collection_id": integer("Optional Collection ID if reading from a Collection.", 1, 0),
			},
			meta: readOnly,
		},
		{
			name:        "even_web_mark_read",
			description: "Mark an article in DKST Even Web Gateway as read (default) or unread.",
			required:    []string{"article_id"},
			properties: map[string]any{
				"article_id": integer("Article ID to update.", 1, 0),
				"read":       map[string]any{"type": "boolean", "description": "true to mark read (default), false to mark unread."},
			},
			meta: sideEffect,
		},
		{
			name:        "even_web_refresh_site",
			description: "Force-refresh a site or Collection in DKST Even Web Gateway to fetch the latest articles immediately.",
			required:    []string{"site_id"},
			properties: map[string]any{
				"site_id": integer("Site or Collection ID from even_web_list_sites to refresh.", 1, 0),
			},
			meta: sideEffect,
		},
	}

	for _, s := range specs {
		schema := map[string]any{
			"type":                 "object",
			"properties":           s.properties,
			"additionalProperties": false,
		}
		if len(s.required) > 0 {
			schema["required"] = s.required
		}
		raw, _ := json.Marshal(schema)
		name := s.name
		if err := r.Register(Definition{
			Name:        name,
			Description: s.description,
			InputSchema: raw,
			Metadata:    s.meta,
		}, func(ctx context.Context, exec ExecutionContext, args json.RawMessage) (Result, error) {
			if exec.EvenWebGateway == nil {
				return Result{IsError: true}, fmt.Errorf("Even Web Gateway is not configured")
			}
			content, err := exec.EvenWebGateway.Execute(ctx, exec.UserID, name, args)
			return Result{Content: content, IsError: err != nil}, err
		}); err != nil {
			panic(err)
		}
	}
}
