package pkg

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jakeslee/ikuai"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

// These fixtures freeze the released Action API behavior, including its units,
// first CPU index, shared id label and partial-success definition of host up.
func TestLegacyMetricsContract(t *testing.T) {
	tests := []struct {
		name    string
		modules []string
		failed  map[string]bool
		calls   []string
	}{
		{"all", nil, nil, []string{"homepage", "monitor_lanip", "monitor_lanipv6", "monitor_iface"}},
		{"partial", nil, map[string]bool{"monitor_lanipv6": true}, []string{"homepage", "monitor_lanip", "monitor_lanipv6", "monitor_iface"}},
		{"failed", nil, map[string]bool{"homepage": true, "monitor_lanip": true, "monitor_lanipv6": true, "monitor_iface": true}, []string{"homepage", "monitor_lanip", "monitor_lanipv6", "monitor_iface"}},
		{"system", []string{"sysStat"}, nil, []string{"homepage"}},
		{"all", []string{"unknown"}, nil, []string{"homepage", "monitor_lanip", "monitor_lanipv6", "monitor_iface"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			logins := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if r.Method != http.MethodPost {
					t.Errorf("unexpected method: %s", r.Method)
				}
				switch r.URL.Path {
				case "/Action/login":
					var payload map[string]string
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Error(err)
					}
					if payload["username"] != "monitor" || payload["passwd"] != "5f4dcc3b5aa765d61d8327deb882cf99" {
						t.Errorf("legacy login payload changed")
					}
					logins++
					http.SetCookie(w, &http.Cookie{Name: "sess_key", Value: "fixture-session"})
					_, _ = w.Write([]byte(`{"code":0}`))
				case "/Action/call":
					cookie, err := r.Cookie("sess_key")
					if err != nil || cookie.Value != "fixture-session" {
						_, _ = w.Write([]byte(`{"code":1008}`))
						return
					}
					var payload struct {
						Action string            `json:"action"`
						Func   string            `json:"func_name"`
						Param  map[string]string `json:"param"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Error(err)
					}
					if payload.Action != "show" {
						t.Errorf("unexpected action: %q", payload.Action)
					}
					wantType := map[string]string{"homepage": "sysstat", "monitor_lanip": "data,total", "monitor_lanipv6": "data,total", "monitor_iface": "iface_check,iface_stream"}[payload.Func]
					if payload.Param["TYPE"] != wantType || wantType == "" {
						t.Errorf("unexpected Action contract: %+v", payload)
					}
					if strings.HasPrefix(payload.Func, "monitor_lan") && payload.Param["limit"] != "0,10000" {
						t.Error("legacy pagination changed")
					}
					calls = append(calls, payload.Func)
					if tt.failed[payload.Func] {
						_, _ = w.Write([]byte(`{"code":123,"message":"fixture failure"}`))
						return
					}
					body, err := os.ReadFile(filepath.Join("testdata", "legacy", payload.Func+".json"))
					if err != nil {
						t.Error(err)
						return
					}
					_, _ = w.Write(body)
				default:
					t.Errorf("legacy must never call another API: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client := ikuai.NewV4(server.URL, "monitor", "password", true, true)
			if _, err := client.Login(); err != nil {
				t.Fatal(err)
			}
			registry := prometheus.NewPedanticRegistry()
			registry.MustRegister(NewIKuaiExporter(client, tt.modules))
			families, err := registry.Gather()
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			for _, f := range families {
				if _, err = expfmt.MetricFamilyToText(&got, f); err != nil {
					t.Fatal(err)
				}
			}
			fixture := filepath.Join("testdata", "legacy", tt.name+".prom")
			want, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != string(want) {
				t.Errorf("legacy metric contract differs from %s:\n%s", fixture, got.String())
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(calls, tt.calls) {
				t.Errorf("calls=%v want=%v", calls, tt.calls)
			}
			if logins != 1 {
				t.Errorf("logins=%d want 1", logins)
			}
		})
	}
}

func TestCollectErrorWithoutUnderlyingError(t *testing.T) {
	e := &CollectError{Type: "sysStat"}
	if e.Error() == "" {
		t.Fatal("business error must have a useful message")
	}
}

// The pinned SDK attaches the current cookie when constructing each request.
// Session refresh therefore takes effect for subsequent requests/scrapes. Freeze
// this existing recovery behavior without replacing the legacy retry protocol.
func TestLegacySessionRecoveryAcrossScrapes(t *testing.T) {
	var mu sync.Mutex
	logins := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Action/login":
			logins++
			http.SetCookie(w, &http.Cookie{Name: "sess_key", Value: "fixture-session"})
			_, _ = w.Write([]byte(`{"code":0}`))
		case "/Action/call":
			c, err := r.Cookie("sess_key")
			if err != nil || c.Value != "fixture-session" {
				_, _ = w.Write([]byte(`{"code":1008}`))
				return
			}
			var p struct {
				Func string `json:"func_name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
				return
			}
			data, err := os.ReadFile(filepath.Join("testdata", "legacy", p.Func+".json"))
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.Write(data)
		default:
			t.Errorf("unexpected API path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := ikuai.NewV4(server.URL, "monitor", "password", true, true)
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(NewIKuaiExporter(client, nil))
	for scrape := 0; scrape < 2; scrape++ {
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		statuses := map[string]float64{}
		hostUp := -1.0
		for _, family := range families {
			for _, m := range family.Metric {
				if family.GetName() == "ikuai_exporter_metrics_collector_status" {
					for _, l := range m.Label {
						if l.GetName() == "type" {
							statuses[l.GetValue()] = m.GetGauge().GetValue()
						}
					}
				}
				if family.GetName() == "ikuai_up" {
					for _, l := range m.Label {
						if l.GetName() == "id" && l.GetValue() == "host" {
							hostUp = m.GetGauge().GetValue()
						}
					}
				}
			}
		}
		want := map[string]float64{"sysStat": 0, "lanDevice": 0, "interfaceInfo": 0}
		if scrape == 0 {
			want["sysStat"] = 1
		}
		if !reflect.DeepEqual(statuses, want) {
			t.Errorf("scrape %d statuses=%v want=%v", scrape, statuses, want)
		}
		if hostUp != 1 {
			t.Errorf("scrape %d host up=%v", scrape, hostUp)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if logins != 4 {
		t.Errorf("legacy login retries=%d want 4", logins)
	}
}
