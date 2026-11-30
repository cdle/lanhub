package app

import (
	"context"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Version is replaced by release builds through -ldflags.
var Version = "dev"

// Run serves the dashboard, or an MCP server over stdio when requested.
func Run(args []string) error {
	flags := flag.NewFlagSet("lanhub", flag.ContinueOnError)
	addr := flags.String("addr", legacyEnv("LANHUB_ADDR", "SITEMAP_ADDR", "127.0.0.1:8080"), "HTTP listen address")
	config := flags.String("config", legacyEnv("LANHUB_CONFIG", "SITEMAP_CONFIG", "sites.json"), "path to configuration")
	transport := flags.String("mcp", envOr("LANHUB_MCP", "http"), "MCP transport: http, stdio, or off")
	write := flags.Bool("mcp-write", os.Getenv("LANHUB_MCP_WRITE") == "true", "enable MCP mutation tools (HTTP requires LANHUB_TOKEN)")
	hosts := flags.String("allowed-hosts", os.Getenv("LANHUB_ALLOWED_HOSTS"), "comma-separated allowed DNS hostnames (IPs and localhost are allowed)")
	version := flags.Bool("version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *version {
		fmt.Fprintln(os.Stdout, "LanHub "+Version)
		return nil
	}
	if *transport != "http" && *transport != "stdio" && *transport != "off" {
		return errors.New("-mcp must be http, stdio, or off")
	}
	token := legacyEnv("LANHUB_TOKEN", "SITEMAP_TOKEN", "")
	if *write && *transport == "http" && token == "" {
		return errors.New("HTTP MCP writes require LANHUB_TOKEN")
	}
	configPath, dataLock, err := lockDataDirectory(*config)
	if err != nil {
		return err
	}
	defer dataLock.Close()
	store, err := OpenStore(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	visits, err := OpenVisitStore(filepath.Join(filepath.Dir(configPath), "visits.json"))
	if err != nil {
		return fmt.Errorf("load visits: %w", err)
	}
	srv := &server{store: store, mon: NewMonitor(store), visits: visits, token: token, mcpWrite: *write, allowedHosts: map[string]bool{}}
	for _, name := range strings.Split(*hosts, ",") {
		if name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), ".")); name != "" {
			srv.allowedHosts[name] = true
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var background sync.WaitGroup
	background.Add(2)
	defer func() {
		stop()
		background.Wait()
	}()
	go func() { defer background.Done(); store.Watch(ctx, 3*time.Second, srv.mon.Kick) }()
	go func() { defer background.Done(); srv.mon.Run(ctx) }()
	if *transport == "stdio" {
		return srv.mcpServer().Run(ctx, &mcp.StdioTransport{})
	}
	handler, err := srv.handler(*transport == "http")
	if err != nil {
		return err
	}
	httpSrv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	result := make(chan error, 1)
	go func() { log.Printf("LanHub %s listening on %s", Version, *addr); result <- httpSrv.ListenAndServe() }()
	select {
	case err := <-result:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdown)
	}
}

// All transports share one data-directory owner, including read-only stdio:
// HTTP always records visits and every process otherwise starts its own probes.
// The OS releases the lock after a crash; never remove the persistent lock file.
func lockDataDirectory(configPath string) (string, *flock.Flock, error) {
	path, err := filepath.EvalSymlinks(configPath)
	if err != nil {
		return "", nil, fmt.Errorf("resolve config: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	lock := flock.New(filepath.Join(filepath.Dir(path), ".lanhub.lock"), flock.SetPermissions(0o600))
	locked, err := lock.TryLock()
	if err != nil {
		_ = lock.Close()
		return "", nil, fmt.Errorf("lock data directory: %w", err)
	}
	if !locked {
		_ = lock.Close()
		return "", nil, errors.New("data directory is already in use; connect to the running instance through HTTP MCP or use a separate data directory")
	}
	return path, lock, nil
}

func legacyEnv(key, legacy, fallback string) string { return envOr(key, envOr(legacy, fallback)) }

func (s *server) handler(enableMCP bool) (http.Handler, error) {
	static, err := fs.Sub(webFS, "web")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/data", s.handleData)
	mux.HandleFunc("POST /api/check", s.requireToken(s.handleCheck))
	mux.HandleFunc("POST /api/visits", s.handleVisitRecord)
	mux.HandleFunc("DELETE /api/visits", s.requireToken(s.handleVisitReset))
	mux.HandleFunc("POST /api/sites", s.requireToken(s.handleSiteAdd))
	mux.HandleFunc("PUT /api/sites", s.requireToken(s.handleSiteUpdate))
	mux.HandleFunc("DELETE /api/sites", s.requireToken(s.handleSiteDelete))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	if enableMCP {
		mcpSrv := s.mcpServer()
		h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpSrv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true})
		// The shared middleware below validates Host and Origin, including explicitly
		// allowed reverse-proxy hostnames, before the SDK receives the request.
		mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.token != "" && !s.authorized(r) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="LanHub"`)
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			h.ServeHTTP(w, r)
		}))
	}
	mux.Handle("/", noCache(http.FileServer(http.FS(static))))
	return withLogging(s.protect(mux)), nil
}

func (s *server) authorized(r *http.Request) bool {
	if s.token == "" {
		return false
	}
	got := r.Header.Get("X-LanHub-Token")
	if got == "" {
		got = r.Header.Get("X-Sitemap-Token")
	}
	if got == "" {
		auth := r.Header.Get("Authorization")
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			got = auth[7:]
		}
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}
func (s *server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.token == "" {
			http.Error(w, "read-only: set LANHUB_TOKEN to enable editing", http.StatusForbidden)
			return
		}
		if !s.authorized(r) {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}
func requestHostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
}
func (s *server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := requestHostname(r.Host)
		if host != "localhost" && net.ParseIP(host) == nil && !s.allowedHosts[host] {
			http.Error(w, "Host is not allowed; configure LANHUB_ALLOWED_HOSTS", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host != r.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
				http.Error(w, "cross-origin request denied", http.StatusForbidden)
				return
			}
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "cross-site request denied", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}
