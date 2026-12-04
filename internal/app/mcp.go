package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listSitesArgs struct {
	Group string `json:"group,omitempty" jsonschema:"Exact group name; omit for all groups"`
}
type searchSitesArgs struct {
	Query string `json:"query" jsonschema:"Case-insensitive search over name URL description tags and group"`
	Group string `json:"group,omitempty" jsonschema:"Optional exact group name"`
}
type statusArgs struct {
	URL string `json:"url,omitempty" jsonschema:"Exact configured URL; omit for all monitored sites"`
}
type siteResult struct {
	Group string `json:"group"`
	siteView
}
type addSiteArgs struct {
	Groups []string `json:"groups" jsonschema:"All category memberships; requires 1 to 64 group names"`
	Site   Site     `json:"site" jsonschema:"Site configuration; only supported service URL schemes are accepted"`
}
type updateSiteArgs struct {
	Group  string   `json:"group" jsonschema:"Original group name"`
	URL    string   `json:"url" jsonschema:"Original exact URL"`
	Groups []string `json:"groups" jsonschema:"Replace all category memberships; requires 1 to 64 group names"`
	Site   Site     `json:"site" jsonschema:"Complete replacement site; omitted optional fields are cleared"`
}
type deleteSiteArgs struct {
	Group string `json:"group" jsonschema:"Exact group name"`
	URL   string `json:"url" jsonschema:"Exact URL to delete"`
}
type visitArgs struct {
	URL string `json:"url" jsonschema:"Exact URL of a configured site"`
}

func (s *server) matchingSites(group, query string) []siteResult {
	out := make([]siteResult, 0)
	seen := make(map[string]bool)
	query = strings.ToLower(strings.TrimSpace(query))
	for _, g := range s.data().Groups {
		if group != "" && g.Name != group {
			continue
		}
		for _, site := range g.Sites {
			hay := strings.ToLower(strings.Join([]string{g.Name, site.Name, site.URL, site.Desc, strings.Join(site.Tags, " ")}, " "))
			if (query == "" || strings.Contains(hay, query)) && !seen[site.ID] {
				seen[site.ID] = true
				out = append(out, siteResult{Group: g.Name, siteView: site})
			}
		}
	}
	return out
}
func jsonTool(value any) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}, StructuredContent: value}, nil, nil
}
func toolFailure(err error) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
}
func mutationResult(err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return toolFailure(err)
	}
	return jsonTool(map[string]bool{"ok": true})
}
func (s *server) mcpServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "lanhub", Version: Version}, nil)
	closed := false
	read := func(name, description string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed}}
	}
	mcp.AddTool(srv, read("list_sites", "List configured LAN services and their latest cached probe status."), func(ctx context.Context, req *mcp.CallToolRequest, args listSitesArgs) (*mcp.CallToolResult, any, error) {
		return jsonTool(map[string]any{"sites": s.matchingSites(args.Group, "")})
	})
	mcp.AddTool(srv, read("search_sites", "Search configured services by name, URL, description, tags or group."), func(ctx context.Context, req *mcp.CallToolRequest, args searchSitesArgs) (*mcp.CallToolResult, any, error) {
		return jsonTool(map[string]any{"sites": s.matchingSites(args.Group, args.Query)})
	})
	mcp.AddTool(srv, read("get_status", "Read cached service health; this does not start new network requests."), func(ctx context.Context, req *mcp.CallToolRequest, args statusArgs) (*mcp.CallToolResult, any, error) {
		data := s.data()
		if args.URL == "" {
			return jsonTool(map[string]any{"stats": data.Stats, "groups": data.Groups, "uptime_seconds": data.UptimeSec})
		}
		found := make([]siteResult, 0)
		for _, site := range s.matchingSites("", "") {
			if site.URL == args.URL {
				found = append(found, site)
			}
		}
		if len(found) == 0 {
			return toolFailure(ErrSiteNotFound)
		}
		return jsonTool(map[string]any{"sites": found})
	})
	for _, resource := range []*mcp.Resource{
		{URI: "lanhub://dashboard", Name: "dashboard", Description: "Navigation, visit rankings and cached health", MIMEType: "application/json"},
		{URI: "lanhub://config", Name: "config", Description: "Current navigation configuration", MIMEType: "application/json"},
	} {
		srv.AddResource(resource, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			var value any
			switch req.Params.URI {
			case "lanhub://dashboard":
				value = s.data()
			case "lanhub://config":
				value = s.store.Get()
			default:
				return nil, errors.New("resource not found")
			}
			body, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "application/json", Text: string(body)}}}, nil
		})
	}
	if !s.mcpWrite {
		return srv
	}
	mutation := func(name, description string, destructive bool) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &closed}}
	}
	mcp.AddTool(srv, mutation("add_site", "Add one service in one or more categories; creates missing groups.", false), func(ctx context.Context, req *mcp.CallToolRequest, args addSiteArgs) (*mcp.CallToolResult, any, error) {
		err := s.store.AddSiteGroups(args.Groups, args.Site)
		if err == nil {
			s.mon.Kick()
		}
		return mutationResult(err)
	})
	mcp.AddTool(srv, mutation("update_site", "Update one logical service selected by its original group and URL; fields sync across categories.", true), func(ctx context.Context, req *mcp.CallToolRequest, args updateSiteArgs) (*mcp.CallToolResult, any, error) {
		err := s.store.UpdateSiteGroups(args.Group, args.URL, args.Site, args.Groups)
		if err == nil {
			s.mon.Kick()
		}
		return mutationResult(err)
	})
	mcp.AddTool(srv, mutation("delete_site", "Remove a service from the selected category; deletes the service when its last membership is removed.", true), func(ctx context.Context, req *mcp.CallToolRequest, args deleteSiteArgs) (*mcp.CallToolResult, any, error) {
		err := s.store.DeleteSite(args.Group, args.URL)
		if err == nil {
			s.mon.Kick()
		}
		return mutationResult(err)
	})
	mcp.AddTool(srv, mutation("check_sites", "Schedule a fresh health check of configured HTTP services. Results update asynchronously.", false), func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		s.mon.Kick()
		return mutationResult(nil)
	})
	mcp.AddTool(srv, mutation("record_visit", "Record one visit to a configured service for quick-access ranking.", false), func(ctx context.Context, req *mcp.CallToolRequest, args visitArgs) (*mcp.CallToolResult, any, error) {
		if !s.visitSiteExists(args.URL) {
			return toolFailure(ErrSiteNotFound)
		}
		return mutationResult(s.visits.Record(args.URL))
	})
	mcp.AddTool(srv, mutation("reset_visits", "Clear the visit count for a configured service.", true), func(ctx context.Context, req *mcp.CallToolRequest, args visitArgs) (*mcp.CallToolResult, any, error) {
		if !s.visitSiteExists(args.URL) {
			return toolFailure(ErrSiteNotFound)
		}
		return mutationResult(s.visits.Reset(args.URL))
	})
	s.addWidgetMCPTools(srv)
	return srv
}
