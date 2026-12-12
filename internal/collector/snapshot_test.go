package collector

import (
	"errors"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"github.com/jakeslee/ikuai-exporter/internal/normalize"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"strings"
	"testing"
	"time"
)

func TestPartialSnapshot(t *testing.T) {
	s := model.Snapshot{Results: []model.Result{
		{Collector: "system", Samples: []model.Sample{{Name: "ikuai_system_uptime_seconds", Value: 42}}, LastSuccess: time.Unix(100, 0)},
		{Collector: "clients_ipv4", Err: errors.New("truncated"), Truncated: true},
	}}
	r := prometheus.NewPedanticRegistry()
	r.MustRegister(New(s, normalize.Options{}))
	if e := testutil.GatherAndCompare(r, strings.NewReader(`# HELP ikuai_scrape_success Whether every enabled collector completed successfully.
# TYPE ikuai_scrape_success gauge
ikuai_scrape_success 0
# HELP ikuai_system_uptime_seconds Router uptime in seconds.
# TYPE ikuai_system_uptime_seconds gauge
ikuai_system_uptime_seconds 42
# HELP ikuai_collector_success Whether a collector returned valid, complete data.
# TYPE ikuai_collector_success gauge
ikuai_collector_success{collector="system"} 1
ikuai_collector_success{collector="clients_ipv4"} 0
# HELP ikuai_collector_truncated Whether pagination was truncated by a local resource limit.
# TYPE ikuai_collector_truncated gauge
ikuai_collector_truncated{collector="system"} 0
ikuai_collector_truncated{collector="clients_ipv4"} 1
`), "ikuai_scrape_success", "ikuai_system_uptime_seconds", "ikuai_collector_success", "ikuai_collector_truncated"); e != nil {
		t.Fatal(e)
	}
}
func TestCounterResetAndOptionalLabels(t *testing.T) {
	for _, value := range []float64{1000, 12} {
		s := model.Snapshot{Results: []model.Result{{Collector: "clients_ipv6", Samples: []model.Sample{{Name: "ikuai_client_transmit_bytes_total", Value: value, Labels: []string{"6", "2001:db8::1", ""}}, {Name: "ikuai_client_info", Value: 1, Labels: []string{"6", "2001:db8::1", "", "example", "comment"}}}}}}
		r := prometheus.NewPedanticRegistry()
		r.MustRegister(New(s, normalize.Options{IncludeDisplayName: true, IncludeComment: true}))
		families, e := r.Gather()
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, f := range families {
			if f.GetName() == "ikuai_client_transmit_bytes_total" {
				found = true
				if f.Metric[0].GetCounter().GetValue() != value {
					t.Fatal("counter must preserve router reset")
				}
			}
		}
		if !found {
			t.Fatal("missing counter")
		}
	}
}
