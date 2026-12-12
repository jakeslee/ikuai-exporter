package ikuaiapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc, change func(*Config)) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	cfg := Config{URL: s.URL}
	if change != nil {
		change(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSystemBearerAndExactNumbers(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v4.0/monitoring/system" || r.Header.Get("Authorization") != "Bearer snapshot-token" {
			t.Errorf("unexpected request")
		}
		fmt.Fprint(w, `{"results":{"sysinfo":{"cpu":["0%"],"memory":{"total":0},"stream":{"total_up":18446744073709551615},"online_user":{"count":0},"verinfo":{"version":"4.0"}}}}`)
	}, nil)
	got, err := c.GetSystem(context.Background(), "snapshot-token")
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Total == nil || *got.Memory.Total != 0 || got.Memory.Available != nil || *got.Stream.TotalUp != ^uint64(0) {
		t.Fatalf("lost numeric absence or precision: %+v", got)
	}
}

func TestInvalidResponsesAreSanitized(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"missing", `{}`, 200}, {"null", `{"results":null}`, 200}, {"missing sysinfo", `{"results":{}}`, 200}, {"wrong type", `{"results":{"sysinfo":"secret"}}`, 200},
		{"trailing", `{"results":{"sysinfo":{}}} {}`, 200}, {"HTML", "<html>secret</html>", 200}, {"unauthorized", "secret", 401}, {"forbidden", "secret", 403}, {"server", "secret", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }, nil)
			_, err := c.GetSystem(context.Background(), "secret")
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "http:") {
				t.Fatalf("unsafe error: %v", err)
			}
		})
	}
}

func TestResponseSizeAndCancellation(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, strings.Repeat("x", 100)) }, func(c *Config) { c.MaxResponseBytes = 10 })
	if _, err := c.GetSystem(context.Background(), "token"); err == nil {
		t.Fatal("expected body bound error")
	}
	c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, func(c *Config) { c.Timeout = 20 * time.Millisecond })
	if _, err := c.GetSystem(context.Background(), "token"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.GetSystem(ctx, "token"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancel: %v", err)
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	var second atomic.Int32
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { second.Add(1) }))
	defer dest.Close()
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, http.StatusFound) }, nil)
	if _, err := c.GetSystem(context.Background(), "token"); err == nil {
		t.Fatal("expected redirect error")
	}
	if second.Load() != 0 {
		t.Fatal("followed redirect")
	}
}

func TestGlobalConcurrency(t *testing.T) {
	var active, maxActive atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		a := active.Add(1)
		for {
			old := maxActive.Load()
			if a <= old || maxActive.CompareAndSwap(old, a) {
				break
			}
		}
		defer active.Add(-1)
		time.Sleep(10 * time.Millisecond)
		fmt.Fprint(w, `{"results":{"ether_info":{}}}`)
	}, func(c *Config) { c.Concurrency = 2 })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.GetPhysical(context.Background(), "token"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if maxActive.Load() > 2 {
		t.Fatalf("max concurrency %d", maxActive.Load())
	}
}

func TestPagination(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		bodies               []string
		maxPages, maxClients int
		truncated, fail      bool
	}{
		{name: "server caps page size", bodies: []string{`{"total":2,"data":[{"id":1,"ip_addr":"192.0.2.1","hostname":"first","signal":"--"}]}`, `{"total":2,"data":[{"id":2,"ip_addr":"192.0.2.2"}]}`}},
		{name: "empty", bodies: []string{`{"total":0,"data":[]}`}},
		{name: "missing total", bodies: []string{`{"data":[]}`}, fail: true},
		{name: "missing data", bodies: []string{`{"total":0}`}, fail: true},
		{name: "premature empty", bodies: []string{`{"total":1,"data":[]}`}, fail: true},
		{name: "no progress", bodies: []string{`{"total":2,"data":[{"id":1,"ip_addr":"192.0.2.1"}]}`, `{"total":2,"data":[{"id":1,"ip_addr":"192.0.2.1"}]}`}, fail: true},
		{name: "max pages", bodies: []string{`{"total":2,"data":[{"id":1,"ip_addr":"192.0.2.1"}]}`}, maxPages: 1, fail: true, truncated: true},
		{name: "max clients", bodies: []string{`{"total":3,"data":[{"id":1,"ip_addr":"192.0.2.1"},{"id":2,"ip_addr":"192.0.2.2"}]}`}, maxClients: 1, fail: true, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") != fmt.Sprint(calls+1) || r.URL.Query().Get("order_by") != "id" {
					t.Error("incorrect pagination query")
				}
				if calls >= len(tc.bodies) {
					t.Error("unexpected additional page")
					w.WriteHeader(500)
					return
				}
				fmt.Fprint(w, `{"results":`+tc.bodies[calls]+`}`)
				calls++
			}, func(c *Config) { c.MaxPages = tc.maxPages; c.MaxClients = tc.maxClients })
			got, err := c.GetClients(context.Background(), "token", "ipv4")
			if (err != nil) != tc.fail {
				t.Fatalf("error = %v", err)
			}
			if errors.Is(err, ErrTruncated) != tc.truncated {
				t.Fatalf("truncated = %v", err)
			}
			if tc.fail && got != nil {
				t.Fatal("partial rows escaped")
			}
			if !tc.fail && got.Total != len(got.Records) {
				t.Fatalf("unexpected records: %+v", got)
			}
		})
	}
}

func TestIPv6DistinctNameAndSignal(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4.0/monitoring/clients-ip6-online" {
			t.Error("wrong IPv6 endpoint")
		}
		fmt.Fprint(w, `{"results":{"total":1,"data":[{"id":1,"ip_addr":"2001:db8::1","termname":"ipv6 name","signal":-55,"vlan_id":4}]}}`)
	}, nil)
	got, err := c.GetClients(context.Background(), "token", "ipv6")
	if err != nil {
		t.Fatal(err)
	}
	if got.Records[0].DisplayName != "ipv6 name" || *got.Records[0].VLANID != 4 {
		t.Fatalf("wrong IPv6 mapping: %+v", got)
	}
}

func TestObservationsIncludeContainerFailures(t *testing.T) {
	var endpoint, result string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"results":{}}`) }, func(c *Config) {
		c.Observe = func(e, r string, d time.Duration) {
			endpoint, result = e, r
			if d < 0 {
				t.Error("invalid duration")
			}
		}
	})
	_, err := c.GetSystem(context.Background(), "token")
	if err == nil || endpoint != "system" || result != "protocol_error" {
		t.Fatalf("observation = %s/%s, error = %v", endpoint, result, err)
	}
}

func TestTokenIsPerCallSnapshot(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		want := "first"
		if calls > 2 {
			want = "second"
		}
		if r.Header.Get("Authorization") != "Bearer "+want {
			t.Error("token unexpectedly changed during a page sequence")
		}
		fmt.Fprintf(w, `{"results":{"total":2,"data":[{"id":%s,"ip_addr":"192.0.2.%s"}]}}`, r.URL.Query().Get("page"), r.URL.Query().Get("page"))
	}, nil)
	if _, err := c.GetClients(context.Background(), "first", "ipv4"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetClients(context.Background(), "second", "ipv4"); err != nil {
		t.Fatal(err)
	}
}

func TestCanceledWhileQueuedDoesNotRequest(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var requests atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		close(entered)
		<-release
		fmt.Fprint(w, `{"results":{"ether_info":{}}}`)
	}, func(c *Config) { c.Concurrency = 1 })
	done := make(chan error, 1)
	go func() { _, err := c.GetPhysical(context.Background(), "token"); done <- err }()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := c.GetPhysical(ctx, "token"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected queue deadline: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d", requests.Load())
	}
}

func TestRequiredInterfaceAndPhysicalContainers(t *testing.T) {
	for _, tc := range []struct {
		body     string
		physical bool
		ok       bool
	}{
		{`{"results":{"iface_check":[],"iface_stream":[]}}`, false, true},
		{`{"results":{"iface_check":[],"iface_stream":null}}`, false, false},
		{`{"results":{"iface_stream":[]}}`, false, false},
		{`{"results":{"ether_info":{}}}`, true, true},
		{`{"results":{"ether_info":null}}`, true, false},
		{`{"results":{}}`, true, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) }, nil)
			var err error
			if tc.physical {
				_, err = c.GetPhysical(context.Background(), "token")
			} else {
				_, err = c.GetInterfaces(context.Background(), "token")
			}
			if (err == nil) != tc.ok {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestUnusedSignalTypeDoesNotBreakClients(t *testing.T) {
	// Firmware 4.0.308 returns numeric IPv4 signal, while the API spec says string.
	// Signal is not collected; either representation must leave core metrics intact.
	for _, version := range []string{"4", "6"} {
		for _, signal := range []string{`"--"`, `0`, `-55`, `null`} {
			t.Run(version+"/"+signal, func(t *testing.T) {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					fmt.Fprintf(w, `{"results":{"total":1,"data":[{"id":1,"ip_addr":"192.0.2.1","hostname":"v4-name","termname":"v6-name","signal":%s,"total_up":123,"connect_num":2}]}}`, signal)
				}, nil)
				got, err := c.GetClients(context.Background(), "token", version)
				if err != nil {
					t.Fatal(err)
				}
				wantName := "v4-name"
				if version == "6" {
					wantName = "v6-name"
				}
				if len(got.Records) != 1 || got.Records[0].DisplayName != wantName || got.Records[0].TotalUp == nil || *got.Records[0].TotalUp != 123 {
					t.Fatal("unused signal changed collected data")
				}
			})
		}
	}
}
