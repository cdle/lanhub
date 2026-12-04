package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Status is the latest probe result for one URL.
type Status struct {
	State     string    `json:"state"` // up | down | unknown
	Code      int       `json:"code,omitempty"`
	LatencyMs int64     `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
	Error     string    `json:"error,omitempty"`
}

// Monitor periodically probes configured URLs with eight workers and a bounded
// queue. A large configuration cannot create one waiting goroutine per URL.
type Monitor struct {
	store *Store

	mu        sync.RWMutex
	status    map[string]Status
	lastStart map[string]time.Time
	running   map[string]bool
	active    map[string]bool
	next      int

	kick  chan struct{}
	start time.Time
}

type probeJob struct {
	url      string
	timeout  time.Duration
	insecure bool
}

func NewMonitor(store *Store) *Monitor {
	return &Monitor{
		store:     store,
		status:    make(map[string]Status),
		lastStart: make(map[string]time.Time),
		running:   make(map[string]bool),
		active:    make(map[string]bool),
		kick:      make(chan struct{}, 1),
		start:     time.Now(),
	}
}

// Kick requests a new round. Repeated requests coalesce while one is pending.
func (m *Monitor) Kick() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func (m *Monitor) Snapshot() map[string]Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]Status, len(m.status))
	for k, v := range m.status {
		out[k] = v
	}
	return out
}

func (m *Monitor) Uptime() time.Duration { return time.Since(m.start) }

// Run schedules probes until cancellation, then waits for its workers to exit.
func (m *Monitor) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	jobs := make(chan probeJob, 8)
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-jobs:
					st := probe(ctx, job.url, job.timeout, job.insecure)
					m.mu.Lock()
					delete(m.running, job.url)
					if ctx.Err() == nil && m.active[job.url] {
						m.status[job.url] = st
					}
					m.mu.Unlock()
				}
			}
		}()
	}
	defer func() {
		cancel()
		workers.Wait()
		m.mu.Lock()
		m.running = make(map[string]bool)
		m.mu.Unlock()
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	m.schedule(jobs)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.schedule(jobs)
		case <-m.kick:
			m.mu.Lock()
			m.lastStart = make(map[string]time.Time)
			m.mu.Unlock()
			m.schedule(jobs)
		}
	}
}

func (m *Monitor) schedule(jobs chan<- probeJob) {
	cfg := m.store.Get()
	now := time.Now()
	sites := cfg.AllSites()
	active := make(map[string]bool, len(sites))
	for _, site := range sites {
		if site.Monitored() && isHTTP(site.URL) {
			active[site.URL] = true
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.active = active
	for siteURL := range m.status {
		if !active[siteURL] {
			delete(m.status, siteURL)
		}
	}
	for siteURL := range m.lastStart {
		if !active[siteURL] {
			delete(m.lastStart, siteURL)
		}
	}
	start := m.next
	for offset := 0; offset < len(sites); offset++ {
		index := (start + offset) % len(sites)
		site := sites[index]
		if !active[site.URL] || m.running[site.URL] || now.Sub(m.lastStart[site.URL]) < cfg.Interval.Duration() {
			continue
		}
		job := probeJob{url: site.URL, timeout: cfg.Timeout.Duration(), insecure: cfg.InsecureSkipVerify}
		select {
		case jobs <- job:
			m.running[site.URL] = true
			m.lastStart[site.URL] = now
			// Start the next scan after the last queued entry. Slow probes
			// must not let early entries repeatedly displace later URLs.
			m.next = (index + 1) % len(sites)
		default:
			// Leave unqueued URLs due for the next scheduler tick.
			return
		}
	}
}

func isHTTP(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func probe(ctx context.Context, siteURL string, timeout time.Duration, insecure bool) Status {
	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: insecure}, // explicitly configured self-signed LAN hosts
		DisableKeepAlives: true,
		ForceAttemptHTTP2: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL, nil)
	if err != nil {
		return Status{State: "down", CheckedAt: time.Now(), Error: "invalid probe URL"}
	}
	req.Header.Set("User-Agent", "LanHub-monitor/1.0")
	req.Header.Set("Accept", "*/*")

	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return Status{State: "down", LatencyMs: latency, CheckedAt: time.Now(), Error: probeError(err)}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	status := Status{State: "up", Code: resp.StatusCode, LatencyMs: latency, CheckedAt: time.Now()}
	if resp.StatusCode >= 500 {
		status.State = "down"
		status.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return status
}

// Transport errors, including nested redirect errors, can contain credentials
// and response-provided URLs. Public status results expose only fixed causes.
func probeError(err error) string {
	if errors.Is(err, context.Canceled) {
		return "request canceled"
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return "request timed out"
	}
	var certificateError *tls.CertificateVerificationError
	if errors.As(err, &certificateError) {
		return "TLS certificate verification failed"
	}
	var dnsError *net.DNSError
	if errors.As(err, &dnsError) {
		return "DNS lookup failed"
	}
	var operationError *net.OpError
	if errors.As(err, &operationError) {
		return "connection failed"
	}
	return "request failed"
}
