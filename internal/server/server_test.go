package server

import (
	"context"
	"fmt"
	"github.com/jakeslee/ikuai-exporter/internal/config"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const systemJSON = `{"message":"Success","results":{"sysinfo":{"cpu":["12.5%","25%"],"cputemp":[62],"freq":["2000"],"memory":{"total":1024,"available":512,"free":256,"cached":128,"buffers":16},"stream":{"upload":123,"download":456,"total_up":1000,"total_down":2000,"connect_num":3,"tcp_connect_num":1,"udp_connect_num":1,"icmp_connect_num":1},"online_user":{"count":1},"uptime":99,"verinfo":{"version":"4.0.test","arch":"x86","sysbit":"x64","modelname":"test"}}}}`

func settings(url string, modules ...string) config.V4 {
	return config.V4{URL: url, Token: "test-token", RequestTimeout: time.Second, ScrapeTimeout: 2 * time.Second, APIConcurrency: 2, MaxRequestsInFlight: 2, ResponseMaxBytes: 1 << 20, PageSize: 2, MaxPages: 2, MaxClients: 4, Modules: modules}
}
func get(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	return w
}
func contains(t *testing.T, body, part string) {
	t.Helper()
	if !strings.Contains(body, part) {
		t.Fatalf("missing %q in response", part)
	}
}
func TestSystemScrapeWithEmptyFrequencies(t *testing.T) {
	// IK-M60 firmware 4.0.318 reports an empty string per core (issue #13).
	payload := strings.NewReplacer(
		`"freq":["2000"]`, `"freq":["",""]`,
		`"cputemp":[62]`, `"cputemp":[]`,
	).Replace(systemJSON)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, payload)
	}))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system")
	cfg.LegacyMetrics = true
	h, err := NewV4Handler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w := get(t, h)
	if w.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", w.Code)
	}
	body := w.Body.String()
	contains(t, body, `ikuai_collector_success{collector="system"} 1`)
	contains(t, body, "ikuai_scrape_success 1")
	contains(t, body, `ikuai_exporter_metrics_collector_status{type="sysStat"} 0`)
	contains(t, body, `ikuai_system_cpu_usage_ratio{cpu="all"} 0.125`)
	contains(t, body, "ikuai_system_memory_used_bytes 524288")
	contains(t, body, "ikuai_system_transmit_bytes_per_second 123")
	if strings.Contains(body, "ikuai_system_cpu_frequency_hertz") {
		t.Fatal("empty frequencies must not produce samples")
	}
}

func TestFreshScrapesPartialFailuresAndTokenRotation(t *testing.T) {
	var calls atomic.Int32
	var fail atomic.Bool
	var token atomic.Value
	token.Store("first")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/api/v4.0/") {
			t.Errorf("wrong request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token.Load().(string) {
			t.Error("wrong token snapshot")
		}
		if fail.Load() {
			http.Error(w, "secret response must not appear", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, systemJSON)
	}))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system")
	cfg.LegacyMetrics = true
	cfg.Token = ""
	cfg.TokenFile = filepath.Join(t.TempDir(), "token")
	if e := os.WriteFile(cfg.TokenFile, []byte("first\n"), 0600); e != nil {
		t.Fatal(e)
	}
	h, e := NewV4Handler(cfg)
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("health triggered router call")
	}
	w := get(t, h)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	contains(t, w.Body.String(), "ikuai_system_uptime_seconds 99")
	contains(t, w.Body.String(), "ikuai_scrape_success 1")
	token.Store("second")
	if e := os.WriteFile(cfg.TokenFile, []byte("second"), 0600); e != nil {
		t.Fatal(e)
	}
	w = get(t, h)
	if calls.Load() != 2 {
		t.Fatal("not a fresh scrape")
	}
	contains(t, w.Body.String(), "ikuai_scrape_success 1")
	fail.Store(true)
	w = get(t, h)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	body := w.Body.String()
	contains(t, body, "ikuai_scrape_success 0")
	contains(t, body, "ikuai_collector_last_success_timestamp_seconds")
	if strings.Contains(body, "ikuai_system_uptime_seconds") || strings.Contains(body, "ikuai_uptime{") || strings.Contains(body, "secret response") {
		t.Fatal("stale values or secret leaked")
	}
	if e := os.Remove(cfg.TokenFile); e != nil {
		t.Fatal(e)
	}
	w = get(t, h)
	contains(t, w.Body.String(), "ikuai_scrape_success 0")
	if calls.Load() != 3 {
		t.Fatal("used stale token after file removal")
	}
}
func TestPaginationFailureDropsOnlyClientModule(t *testing.T) {
	var clientCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/system") {
			fmt.Fprint(w, systemJSON)
			return
		}
		clientCalls.Add(1)
		fmt.Fprint(w, `{"results":{"total":100,"data":[{"id":1,"ip_addr":"192.0.2.1","mac":"","total_up":10,"total_down":20,"connect_num":1}]}}`)
	}))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system", "clients_ipv4")
	cfg.MaxPages = 1
	cfg.LegacyMetrics = true
	h, e := NewV4Handler(cfg)
	if e != nil {
		t.Fatal(e)
	}
	w := get(t, h)
	body := w.Body.String()
	contains(t, body, `ikuai_collector_truncated{collector="clients_ipv4"} 1`)
	contains(t, body, `ikuai_collector_success{collector="system"} 1`)
	contains(t, body, "ikuai_system_uptime_seconds 99")
	contains(t, body, `ikuai_exporter_metrics_collector_status{type="lanDevice"} 1`)
	if strings.Contains(body, "ikuai_client_info") || strings.Contains(body, "ikuai_clients_reported") || strings.Contains(body, "ikuai_device_info") {
		t.Fatal("partial client rows exported")
	}
	if clientCalls.Load() != 1 {
		t.Fatal("pagination exceeded limit")
	}
}
func TestTimeoutBudgetAndClientCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/interfaces-status") {
			fmt.Fprint(w, `{"results":{"iface_check":[],"iface_stream":[]}}`)
			return
		}
		<-r.Context().Done()
	}))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system", "interfaces")
	h, e := NewV4Handler(cfg)
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("X-Prometheus-Scrape-Timeout-Seconds", "0.6")
	w := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(w, req)
	if time.Since(start) > time.Second {
		t.Fatal("scrape budget ignored")
	}
	contains(t, w.Body.String(), `ikuai_collector_success{collector="system"} 0`)
	contains(t, w.Body.String(), `ikuai_collector_success{collector="interfaces"} 1`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req = httptest.NewRequest("GET", "/metrics", nil).WithContext(ctx)
	w = httptest.NewRecorder()
	start = time.Now()
	h.ServeHTTP(w, req)
	if time.Since(start) > time.Second {
		t.Fatal("client cancellation ignored")
	}
}
func TestGlobalConcurrencyAndOverload(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 10)
	var active, max atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for {
			old := max.Load()
			if n <= old || max.CompareAndSwap(old, n) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		if strings.HasSuffix(r.URL.Path, "/system") {
			fmt.Fprint(w, systemJSON)
		} else {
			fmt.Fprint(w, `{"results":{"iface_check":[],"iface_stream":[]}}`)
		}
	}))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system")
	cfg.RequestTimeout = 3 * time.Second
	cfg.ScrapeTimeout = 4 * time.Second
	h, e := NewV4Handler(cfg)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/metrics", nil))
		}()
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("requests not started")
		}
	}
	// Each scrape has exactly one in-flight API request, so two started requests
	// prove both HTTP slots are occupied before we assert overload.
	deadline := time.Now().Add(time.Second)
	overloaded := false
	for time.Now().Before(deadline) {
		w := get(t, h)
		if w.Code == 503 {
			overloaded = true
			break
		}
	}
	close(release)
	wg.Wait()
	if !overloaded {
		t.Fatal("HTTP scrape limit not enforced")
	}
	if max.Load() > 2 {
		t.Fatalf("global API concurrency %d", max.Load())
	}
}
func TestClientsDisappearWithoutCachedSeries(t *testing.T) {
	var empty atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if empty.Load() {
			fmt.Fprint(w, `{"results":{"total":0,"data":[]}}`)
		} else {
			fmt.Fprint(w, `{"results":{"total":1,"data":[{"ip_addr":"2001:db8::1","mac":"","total_up":10,"total_down":20,"connect_num":0,"upload":1,"download":2}]}}`)
		}
	}))
	defer upstream.Close()
	h, e := NewV4Handler(settings(upstream.URL, "clients_ipv6"))
	if e != nil {
		t.Fatal(e)
	}
	contains(t, get(t, h).Body.String(), "ikuai_client_info")
	empty.Store(true)
	body := get(t, h).Body.String()
	if strings.Contains(body, "ikuai_client_info") {
		t.Fatal("disappeared client retained")
	}
	contains(t, body, `ikuai_clients_reported{ip_version="6"} 0`)
	contains(t, body, "ikuai_scrape_success 1")
}

// net.Pipe has no send buffer: a client that never reads blocks the first response
// write. The actual HTTP connection deadline must still let this handler finish.
func TestSlowReaderReleasesScrapeSlot(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, systemJSON) }))
	defer upstream.Close()
	cfg := settings(upstream.URL, "system")
	cfg.RequestTimeout = 100 * time.Millisecond
	cfg.ScrapeTimeout = 100 * time.Millisecond
	h, err := NewV4Handler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	listener := &pipeListener{connections: make(chan net.Conn, 1), closed: make(chan struct{})}
	listener.connections <- serverConn
	done := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r); close(done) })}
	defer srv.Close()
	go srv.Serve(listener)
	if _, err := fmt.Fprint(clientConn, "GET /metrics HTTP/1.1\r\nHost: exporter\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("slow reader held scrape slot past write deadline")
	}
}

type pipeListener struct {
	connections chan net.Conn
	closed      chan struct{}
	once        sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }
