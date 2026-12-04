package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/dop251/goja"
)

func init() {
	// Goja's backtracking regexp fallback runs in native Go and cannot be
	// interrupted by vm.Interrupt. Set this once before concurrent compilation;
	// changing the package default in individual collectors would race.
	regexp2.DefaultMatchTimeout = 200 * time.Millisecond
}

// executeWidget only exposes bounded same-origin HTTP reads and JSON to trusted
// administrator scripts. Goja is an interpreter, not an operating-system sandbox.
func executeWidget(parent context.Context, site Site, c WidgetConfig, insecure bool, system ...map[string]any) (data json.RawMessage, err error) {
	defer func() {
		if recover() != nil {
			data = nil
			err = errors.New("script failed")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	stopInterrupt := context.AfterFunc(ctx, func() { vm.Interrupt("execution deadline exceeded") })
	defer stopInterrupt()
	base, baseErr := url.Parse(site.URL)
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure}, TLSHandshakeTimeout: 2 * time.Second, ResponseHeaderTimeout: 2 * time.Second, MaxResponseHeaderBytes: 16 << 10, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	sameOrigin := func(u *url.URL) bool {
		return baseErr == nil && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Scheme, base.Scheme) && strings.EqualFold(u.Host, base.Host)
	}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !sameOrigin(req.URL) {
			return errors.New("redirect blocked")
		}
		return nil
	}}
	calls := 0
	request := func(call goja.FunctionCall, onlyJSON bool) goja.Value {
		calls++
		if calls > 4 {
			panic(vm.NewGoError(errors.New("request limit reached")))
		}
		if baseErr != nil || base.User != nil || !isHTTP(site.URL) {
			panic(vm.NewGoError(errors.New("HTTP site required")))
		}
		ref, e := url.Parse(call.Argument(0).String())
		if e != nil {
			panic(vm.NewGoError(errors.New("invalid request URL")))
		}
		target := base.ResolveReference(ref)
		if !sameOrigin(target) {
			panic(vm.NewGoError(errors.New("only same-origin HTTP reads are allowed")))
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if e != nil {
			panic(vm.NewGoError(errors.New("invalid request")))
		}
		req.Header.Set("Accept", "application/json, text/plain;q=0.8, */*;q=0.1")
		for name, value := range c.Headers {
			req.Header.Set(name, value)
		}
		resp, e := client.Do(req)
		if e != nil {
			panic(vm.NewGoError(errors.New("HTTP request failed")))
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
		if e != nil || len(raw) > 1<<20 {
			panic(vm.NewGoError(errors.New("HTTP response exceeds limit")))
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			panic(vm.NewGoError(errors.New("HTTP response was not successful")))
		}
		var parsed any
		if e = json.Unmarshal(raw, &parsed); e != nil && onlyJSON {
			panic(vm.NewGoError(errors.New("HTTP response is not JSON")))
		}
		if onlyJSON {
			return vm.ToValue(parsed)
		}
		return vm.ToValue(map[string]any{"status": resp.StatusCode, "body": string(raw), "json": parsed})
	}
	_ = vm.Set("site", map[string]any{"id": site.ID, "name": site.Name, "url": site.URL})
	variables := widgetSystemVariables(site, "", Status{})
	if len(system) > 0 {
		for name := range variables {
			if value, ok := system[0][name]; ok {
				variables[name] = value
			}
		}
	}
	_ = vm.Set("variables", variables)
	lan := make(map[string]any, len(variables))
	for name, value := range variables {
		_ = vm.Set(name, value)
		lan[strings.TrimPrefix(name, "lan_")] = value
	}
	_ = vm.Set("lan", lan)
	host := vm.NewObject()
	_ = host.Set("get", func(call goja.FunctionCall) goja.Value { return request(call, false) })
	_ = host.Set("getJSON", func(call goja.FunctionCall) goja.Value { return request(call, true) })
	_ = vm.Set("http", host)
	var emitted goja.Value
	hasEmission := false
	_ = vm.Set("emit", func(call goja.FunctionCall) goja.Value {
		// Publish only after the entire collector succeeds and its final value
		// passes the JSON, deadline and size checks below.
		emitted, hasEmission = call.Argument(0), true
		return goja.Undefined()
	})
	program, e := goja.Compile("widget.js", "(function(){'use strict';\n"+c.Script+"\n})()", true)
	if e != nil {
		return nil, errors.New("invalid script")
	}
	_, e = vm.RunProgram(program)
	if e != nil || ctx.Err() != nil {
		return nil, errors.New("script execution failed")
	}
	if !hasEmission {
		return nil, errors.New("script must call emit with an object")
	}
	// Stringify under the same deadline, including custom toJSON implementations.
	_ = vm.Set("__widgetOutput", emitted)
	encoded, e := vm.RunString("if (__widgetOutput instanceof Promise) { throw new Error('asynchronous scripts are unsupported'); } JSON.stringify(__widgetOutput)")
	if e != nil || goja.IsUndefined(encoded) || ctx.Err() != nil {
		return nil, errors.New("script must emit JSON")
	}
	raw := []byte(encoded.String())
	if len(raw) > 64<<10 {
		return nil, errors.New("widget output exceeds 64 KiB")
	}
	var object map[string]any
	if e = json.Unmarshal(raw, &object); e != nil || object == nil {
		return nil, errors.New("script must emit an object")
	}
	nodes := 0
	if !boundedWidgetJSON(object, 0, &nodes) {
		return nil, errors.New("widget output is too complex")
	}
	return json.RawMessage(raw), nil
}

// Values are a snapshot of the saved entry and its latest health probe. Only
// display fields are exposed; neither private headers nor server settings enter
// the script through this map.
func widgetSystemVariables(site Site, group string, status Status) map[string]any {
	state, code, checked := "none", 0, ""
	var delay any
	if site.Monitored() && isHTTP(site.URL) {
		state = "unknown"
		if status.State == "up" || status.State == "down" {
			state = status.State
		}
		code = status.Code
		if !status.CheckedAt.IsZero() {
			checked = status.CheckedAt.UTC().Format(time.RFC3339Nano)
			delay = status.LatencyMs
		}
	}
	return map[string]any{
		"lan_id": site.ID, "lan_name": site.Name, "lan_url": site.URL,
		"lan_desc": site.Desc, "lan_icon": site.Icon, "lan_group": group,
		"lan_delay": delay, "lan_status": state, "lan_status_code": code,
		"lan_checked_at": checked,
	}
}

func widgetSiteGroup(cfg Config, id string) string {
	for _, group := range cfg.Groups {
		for _, site := range group.Sites {
			if site.ID == id {
				return group.Name
			}
		}
	}
	return ""
}

func boundedWidgetJSON(v any, depth int, nodes *int) bool {
	*nodes++
	if depth > 12 || *nodes > 2048 {
		return false
	}
	switch v := v.(type) {
	case map[string]any:
		for k, item := range v {
			if len(k) > 256 || !boundedWidgetJSON(item, depth+1, nodes) {
				return false
			}
		}
	case []any:
		if len(v) > 128 {
			return false
		}
		for _, item := range v {
			if !boundedWidgetJSON(item, depth+1, nodes) {
				return false
			}
		}
	case string:
		return len(v) <= 8192
	case float64:
		return !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	return true
}
