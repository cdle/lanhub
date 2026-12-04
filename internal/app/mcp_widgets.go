package app

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type widgetIDArgs struct {
	ID string `json:"id" jsonschema:"Stable ID of a configured site, returned by list_sites or search_sites"`
}

// Pointers preserve omitted values when an MCP client changes only one part of
// a card. Empty strings clear renderer fields; an empty headers object clears
// private headers. No credentials are filled in by schema defaults.
type widgetConfigPatch struct {
	Enabled         *bool              `json:"enabled,omitempty"`
	Public          *bool              `json:"public,omitempty"`
	Layout          *string            `json:"layout,omitempty"`
	Theme           *string            `json:"theme,omitempty"`
	IntervalSeconds *int               `json:"interval_seconds,omitempty"`
	Script          *string            `json:"script,omitempty" jsonschema:"Server-side synchronous JavaScript collector that must call emit(data) with a JSON object; omitted preserves saved source"`
	Headers         *map[string]string `json:"headers,omitempty" jsonschema:"Replace private HTTP headers; omit to preserve them or supply an empty object to clear"`
	CustomHTML      *string            `json:"custom_html,omitempty"`
	CustomCSS       *string            `json:"custom_css,omitempty"`
	CustomJS        *string            `json:"custom_js,omitempty"`
}

type updateWidgetArgs struct {
	ID     string             `json:"id" jsonschema:"Stable ID of a configured site"`
	Config *widgetConfigPatch `json:"config" jsonschema:"Partial information-card configuration; omitted fields retain saved values"`
}

type testWidgetArgs struct {
	ID     string             `json:"id" jsonschema:"Stable ID of a configured site"`
	Config *widgetConfigPatch `json:"config,omitempty" jsonschema:"Optional overrides applied to saved configuration for this test only; never saved"`
}

func (p widgetConfigPatch) apply(c WidgetConfig) WidgetConfig {
	c = cloneWidgetConfig(c)
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if p.Public != nil {
		c.Public = *p.Public
	}
	if p.Layout != nil {
		c.Layout = *p.Layout
	}
	if p.Theme != nil {
		c.Theme = *p.Theme
	}
	if p.IntervalSeconds != nil {
		c.IntervalSeconds = *p.IntervalSeconds
	}
	if p.Script != nil {
		c.Script = *p.Script
	}
	if p.Headers != nil {
		c.Headers = cloneWidgetConfig(WidgetConfig{Headers: *p.Headers}).Headers
	}
	if p.CustomHTML != nil {
		c.CustomHTML = *p.CustomHTML
	}
	if p.CustomCSS != nil {
		c.CustomCSS = *p.CustomCSS
	}
	if p.CustomJS != nil {
		c.CustomJS = *p.CustomJS
	}
	return c
}

func (s *server) mcpWidgetConfig(id string) (Config, Site, WidgetConfig, error) {
	if s.widgets == nil || s.store == nil {
		return Config{}, Site{}, WidgetConfig{}, errors.New("information cards unavailable")
	}
	cfg := s.store.Get()
	for _, site := range cfg.AllSites() {
		if site.ID == id && id != "" {
			c, ok := s.widgets.Config(id)
			if !ok {
				c = defaultWidgetConfig()
			}
			return cfg, site, c, nil
		}
	}
	return Config{}, Site{}, WidgetConfig{}, ErrSiteNotFound
}

// addWidgetMCPTools is called only after the server's existing write-mode gate.
// Config reads also require this gate because scripts and headers are private.
func (s *server) addWidgetMCPTools(srv *mcp.Server) {
	if !s.mcpWrite {
		return
	}
	closed := false
	tool := func(name, description string, readOnly, destructive bool) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive, OpenWorldHint: &closed}}
	}
	mcp.AddTool(srv, tool("get_widget_config", "Read one site's private information-card configuration, including collector source and HTTP headers. Returns defaults when no card is saved. Requires MCP write mode.", true, false), func(ctx context.Context, req *mcp.CallToolRequest, args widgetIDArgs) (*mcp.CallToolResult, any, error) {
		_, _, c, err := s.mcpWidgetConfig(args.ID)
		if err != nil {
			return toolFailure(err)
		}
		return jsonTool(c)
	})
	mcp.AddTool(srv, tool("update_widget_config", "Save a partial information-card configuration for one site. Omitted fields, including private headers and source, retain saved values. A new card starts from the editor defaults.", false, true), func(ctx context.Context, req *mcp.CallToolRequest, args updateWidgetArgs) (*mcp.CallToolResult, any, error) {
		_, _, c, err := s.mcpWidgetConfig(args.ID)
		if err != nil {
			return toolFailure(err)
		}
		if args.Config == nil {
			return toolFailure(errors.New("partial widget configuration is required"))
		}
		c = args.Config.apply(c)
		if err := validateWidgetConfig(&c); err != nil {
			return toolFailure(err)
		}
		if err := s.widgets.Save(args.ID, &c); err != nil {
			return toolFailure(errors.New("unable to save widget"))
		}
		return mutationResult(nil)
	})
	mcp.AddTool(srv, tool("test_widget", "Run a saved information-card collector with optional partial overrides without saving. Uses the same deadline, same-origin HTTP rules, private headers, system variables and shared worker limit as the editor test.", false, false), func(ctx context.Context, req *mcp.CallToolRequest, args testWidgetArgs) (*mcp.CallToolResult, any, error) {
		cfg, site, c, err := s.mcpWidgetConfig(args.ID)
		if err != nil {
			return toolFailure(err)
		}
		if args.Config != nil {
			c = args.Config.apply(c)
		}
		if err := validateWidgetConfig(&c); err != nil {
			return toolFailure(err)
		}
		select {
		case s.widgets.slots <- struct{}{}:
			defer func() { <-s.widgets.slots }()
		default:
			return toolFailure(errors.New("widget workers busy"))
		}
		var status Status
		if s.mon != nil {
			status = s.mon.Snapshot()[site.URL]
		}
		data, err := executeWidget(ctx, site, c, cfg.InsecureSkipVerify, widgetSystemVariables(site, widgetSiteGroup(cfg, site.ID), status))
		if err != nil {
			return toolFailure(errors.New("Script failed, timed out, or emitted unsupported data"))
		}
		return jsonTool(map[string]any{"data": data})
	})
	mcp.AddTool(srv, tool("delete_widget_config", "Delete a site's saved information-card configuration and cached summary, retaining the navigation site itself.", false, true), func(ctx context.Context, req *mcp.CallToolRequest, args widgetIDArgs) (*mcp.CallToolResult, any, error) {
		if _, _, _, err := s.mcpWidgetConfig(args.ID); err != nil {
			return toolFailure(err)
		}
		if err := s.widgets.Save(args.ID, nil); err != nil {
			return toolFailure(errors.New("unable to delete widget"))
		}
		return mutationResult(nil)
	})
	mcp.AddTool(srv, tool("refresh_widgets", "Schedule fresh collection for enabled information cards. Results update asynchronously; no configuration is changed.", false, false), func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		if s.widgets == nil {
			return toolFailure(errors.New("information cards unavailable"))
		}
		s.widgets.Kick()
		return mutationResult(nil)
	})
}
