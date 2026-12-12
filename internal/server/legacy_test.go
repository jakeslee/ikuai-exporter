package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jakeslee/ikuai-exporter/internal/config"
	"github.com/spf13/pflag"
)

func TestLegacyMetricsSwitchUsesSameRESTScrape(t *testing.T) {
	for _, setting := range []string{"default", "true", "false"} {
		t.Run(setting, func(t *testing.T) {
			var calls, stage atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/api/v4.0/monitoring/") || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if stage.Load() == 2 || (stage.Load() == 1 && strings.HasSuffix(r.URL.Path, "clients-ip6-online")) {
					http.Error(w, "unavailable", 503)
					return
				}
				switch r.URL.Path {
				case "/api/v4.0/monitoring/system":
					fmt.Fprint(w, systemJSON)
				case "/api/v4.0/monitoring/interfaces-status":
					fmt.Fprint(w, `{"results":{"iface_check":[],"iface_stream":[]}}`)
				case "/api/v4.0/monitoring/clients-online":
					if stage.Load() == 3 {
						fmt.Fprint(w, `{"results":{"total":0,"data":[]}}`)
						return
					}
					fmt.Fprint(w, `{"results":{"total":1,"data":[{"id":1,"ip_addr":"192.0.2.1","mac":"02:00:00:00:00:01","hostname":"desktop","comment":"office","upload":7,"download":8,"total_up":10,"total_down":20,"connect_num":2}]}}`)
				case "/api/v4.0/monitoring/clients-ip6-online":
					fmt.Fprint(w, `{"results":{"total":1,"data":[{"id":1,"ip_addr":"2001:db8::1","mac":"02:00:00:00:00:01","termname":"desktop-v6","comment":"office","upload":9,"download":10,"total_up":30,"total_down":40,"connect_num":3}]}}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			f := pflag.NewFlagSet("test", pflag.ContinueOnError)
			config.AddFlags(f)
			args := []string{"--api-version=v4", "--url=" + upstream.URL, "--token=test-token", "--modules=system,interfaces,clients_ipv4,clients_ipv6"}
			if setting != "default" {
				args = append(args, "--legacy-metrics="+setting)
			}
			if err := f.Parse(args); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(f)
			if err != nil {
				t.Fatal(err)
			}
			h, err := NewV4Handler(cfg.V4)
			if err != nil {
				t.Fatal(err)
			}
			for step := int32(0); step < 4; step++ {
				stage.Store(step)
				w := get(t, h)
				if w.Code != 200 {
					t.Fatalf("status %d: %s", w.Code, w.Body.String())
				}
				body := w.Body.String()
				if calls.Load() != 4*(step+1) {
					t.Fatalf("extra requests: %d", calls.Load())
				}
				wantLegacy := setting != "false"
				if strings.Contains(body, "# TYPE ikuai_up gauge") != wantLegacy {
					t.Fatal("compatibility switch not respected")
				}
				if step == 2 {
					contains(t, body, "ikuai_scrape_success 0")
					if strings.Contains(body, "ikuai_system_info{") || strings.Contains(body, "ikuai_version{") || strings.Contains(body, "ikuai_device_info{") {
						t.Fatal("stale business metrics")
					}
					if wantLegacy {
						contains(t, body, `ikuai_up{id="host"} 0`)
					}
					continue
				}
				contains(t, body, "ikuai_system_memory_total_bytes 1.048576e+06")
				if wantLegacy {
					contains(t, body, "ikuai_memory_size_bytes 1024")
					contains(t, body, `ikuai_cpu_usage_ratio{id="core/0"} 0.125`)
					contains(t, body, `ikuai_up{id="host"} 1`)
					if step != 3 {
						contains(t, body, `ikuai_device_info{comment="office",hostname="desktop",id="device/192.0.2.1",ip_addr="192.0.2.1",ip_version="4",mac="02:00:00:00:00:01"} 1`)
						contains(t, body, `ikuai_network_send_kbytes_per_second{id="device/192.0.2.1"} 7`)
					}
					if step == 1 {
						contains(t, body, `ikuai_exporter_metrics_collector_status{type="lanDevice"} 1`)
					} else {
						contains(t, body, `ikuai_exporter_metrics_collector_status{type="lanDevice"} 0`)
						contains(t, body, `hostname="desktop-v6"`)
					}
				} else if strings.Contains(body, "ikuai_memory_size_bytes") || strings.Contains(body, "ikuai_device_info") {
					t.Fatal("legacy metrics remain when disabled")
				}
				// A client disappearing must be reflected in both formats without a cache.
				if step == 3 && (strings.Contains(body, `ip="192.0.2.1"`) || strings.Contains(body, `id="device/192.0.2.1"`)) {
					t.Fatal("disappeared client remained")
				}
				if step == 1 && strings.Contains(body, `id="device/2001:db8::1"`) {
					t.Fatal("failed IPv6 response retained data")
				}
			}
		})
	}
}
