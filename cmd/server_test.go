package cmd

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jakeslee/ikuai-exporter/internal/config"
)

func testConfig(t *testing.T, args ...string) config.Config {
	t.Helper()
	command := newServerCommand()
	if err := command.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(command.Flags())
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestOldCommandAndTokenUseActionOnly(t *testing.T) {
	t.Setenv("IKUAI_API_VERSION", "")
	var mu sync.Mutex
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/Action/") {
			t.Errorf("unexpected legacy request: %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/Action/login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["username"] != "monitor" || body["passwd"] != "5f4dcc3b5aa765d61d8327deb882cf99" {
				t.Error("legacy authentication changed")
			}
			http.SetCookie(w, &http.Cookie{Name: "sess_key", Value: "fixture"})
			_, _ = io.WriteString(w, `{"code":0}`)
		case "/Action/call":
			if cookie, err := r.Cookie("sess_key"); err != nil || cookie.Value != "fixture" {
				_, _ = io.WriteString(w, `{"code":1008}`)
				return
			}
			body, err := os.ReadFile("../pkg/testdata/legacy/homepage.json")
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	cfg := testConfig(t, "--url="+upstream.URL, "--username=monitor", "--password=password", "--modules=sysStat", "--token=unused", "--legacy-metrics=false")
	handler, err := newHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != 200 {
			t.Fatalf("health code %d", r.Code)
		}
	}
	mu.Lock()
	before := len(paths)
	mu.Unlock()
	if before != 0 {
		t.Fatal("health endpoints must not access router")
	}
	// The pinned legacy SDK retries with its original request cookie. Its first
	// scrape can finish with failure after acquiring a session; the next scrape
	// uses the refreshed session. Preserve this established SDK behavior.
	warmup := httptest.NewRecorder()
	handler.ServeHTTP(warmup, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "ikuai_cpu_usage_ratio") || strings.Contains(response.Body.String(), "ikuai_system_cpu_usage_ratio") {
		t.Fatal("legacy metric contract changed")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) == 0 {
		t.Fatal("legacy did not request router")
	}
	for _, path := range paths {
		if path != "/Action/login" && path != "/Action/call" {
			t.Errorf("unexpected path %q", path)
		}
	}
}

func TestV4TokenFromEnvironment(t *testing.T) {
	const token = "fixture-token+/="
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4.0/monitoring/interfaces-status" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("expected REST request with the environment token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"message":"Success","results":{"iface_check":[],"iface_stream":[]}}`)
	}))
	defer upstream.Close()
	t.Setenv("IKUAI_API_VERSION", "v4")
	t.Setenv("IKUAI_URL", upstream.URL)
	t.Setenv("IKUAI_MODULES", "interfaces")
	t.Setenv("IKUAI_TOKEN", token)
	t.Setenv("IKUAI_TOKEN_FILE", "")
	handler, err := newHandler(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "ikuai_scrape_success 1") || strings.Contains(body, token) {
		t.Fatal("expected successful scrape without exposing the environment token")
	}
}

func TestV4TrafficTableComments(t *testing.T) {
	// Keep the default case independent of the invoking shell.
	t.Setenv("IKUAI_INCLUDE_COMMENT", "")
	if err := os.Unsetenv("IKUAI_INCLUDE_COMMENT"); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4.0/monitoring/interfaces-status":
			_, _ = io.WriteString(w, `{"message":"Success","results":{
				"iface_check":[{"interface":"wan1","comment":"线路一","result":"success","updatetime":"1700000000"}],
				"iface_stream":[{"interface":"wan1","comment":"","total_up":100,"total_down":200,"upload":1,"download":2,"connect_num":"3"}]}}`)
		case "/api/v4.0/monitoring/clients-online":
			_, _ = io.WriteString(w, `{"message":"Success","results":{"total":1,"data":[
				{"ip_addr":"192.0.2.1","hostname":"private-name","comment":"代理网关","total_up":100,"total_down":200,"connect_num":3}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	args := []string{"--api-version=v4", "--url=" + upstream.URL, "--token=fixture", "--token-file=", "--modules=interfaces,clients_ipv4", "--legacy-metrics=false"}
	for _, enabled := range []bool{true, false} {
		if !enabled {
			t.Setenv("IKUAI_INCLUDE_COMMENT", "false")
		}
		handler, err := newHandler(testConfig(t, args...))
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		body := response.Body.String()
		if !strings.Contains(body, "ikuai_scrape_success 1") || strings.Contains(body, "private-name") {
			t.Fatal("expected successful scrape without client names")
		}
		for _, comment := range []string{`comment="线路一"`, `comment="代理网关"`} {
			if strings.Contains(body, comment) != enabled {
				t.Errorf("expected %s presence to be %t", comment, enabled)
			}
		}
	}
}

func TestV4AuthFailureNeverFallsBack(t *testing.T) {
	t.Setenv("IKUAI_TOKEN_FILE", "")
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != "/api/v4.0/monitoring/system" {
			t.Errorf("v4 crossed backend: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("Bearer token missing")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer upstream.Close()
	cfg := testConfig(t, "--api-version=v4", "--url="+upstream.URL, "--token=fixture-token", "--username=unused", "--password=unused", "--modules=system")
	handler, err := newHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if calls != 1 {
		t.Fatalf("expected one REST request, got %d", calls)
	}
	if response.Code != 200 || !strings.Contains(response.Body.String(), "ikuai_scrape_success 0") || !strings.Contains(response.Body.String(), `ikuai_up{id="host"} 0`) {
		t.Fatal("failure must expose v4 and compatibility failure states without fallback")
	}
}

func TestUnknownVersionFailsBeforeNetwork(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer upstream.Close()
	command := newRootCommand()
	command.SetArgs([]string{"server", "--api-version=v5", "--url=" + upstream.URL})
	if err := command.Execute(); err == nil {
		t.Fatal("invalid version accepted")
	}
	if calls != 0 {
		t.Fatal("invalid version accessed router")
	}
}

func TestServeGracefullyWaitsForActiveRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	serveDone := make(chan error, 1)
	requestDone := make(chan error, 1)
	go func() {
		serveDone <- serve(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
			_, _ = io.WriteString(w, "finished")
		}))
	}()
	go func() {
		response, err := http.Get("http://" + listener.Addr().String())
		if err == nil {
			_, err = io.ReadAll(response.Body)
			response.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-serveDone:
		t.Fatalf("shutdown returned before request completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-requestDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not finish")
	}
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not finish")
	}
}
