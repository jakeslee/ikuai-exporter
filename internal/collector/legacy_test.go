package collector

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"github.com/jakeslee/ikuai-exporter/internal/normalize"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Compare REST-derived compatibility metrics with the frozen original exporter,
// not a golden generated from the new implementation.
func TestLegacyMetricsMatchOriginalGolden(t *testing.T) {
	read := func(name string, dst any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("../../pkg/testdata/legacy", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatal(err)
		}
	}
	var sys struct {
		Results struct {
			System ikuaiapi.System `json:"sysstat"`
		} `json:"results"`
	}
	read("homepage", &sys)
	var iface struct {
		Results ikuaiapi.Interfaces `json:"results"`
	}
	read("monitor_iface", &iface)
	client := func(file, version string) []model.Sample {
		var page struct {
			Results struct {
				Total int `json:"total"`
				Data  []struct {
					ikuaiapi.ClientRecord
					Hostname string `json:"hostname"`
				} `json:"data"`
			} `json:"results"`
		}
		read(file, &page)
		data := &ikuaiapi.Clients{Total: page.Results.Total}
		for _, row := range page.Results.Data {
			row.DisplayName = row.Hostname
			data.Records = append(data.Records, row.ClientRecord)
		}
		return normalize.LegacyClients(data, version, normalize.Options{})
	}
	base := []model.Result{
		{Collector: "system", LegacySamples: normalize.LegacySystem(&sys.Results.System)},
		{Collector: "interfaces", LegacySamples: normalize.LegacyInterfaces(&iface.Results, time.Unix(100, 0))},
		{Collector: "clients_ipv4", LegacySamples: client("monitor_lanip", "4")},
		{Collector: "clients_ipv6", LegacySamples: client("monitor_lanipv6", "6")},
	}
	for _, name := range []string{"all", "partial", "failed", "system"} {
		t.Run(name, func(t *testing.T) {
			rows := append([]model.Result(nil), base...)
			if name == "system" {
				rows = rows[:1]
			}
			for i := range rows {
				if name == "failed" || (name == "partial" && rows[i].Collector == "clients_ipv6") {
					rows[i].Err = errors.New("unavailable")
					rows[i].LegacySamples = nil
				}
			}
			r := prometheus.NewPedanticRegistry()
			r.MustRegister(NewLegacy(model.Snapshot{Results: rows}))
			f, err := os.Open(filepath.Join("../../pkg/testdata/legacy", name+".prom"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := testutil.GatherAndCompare(r, f); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLegacyHealthGroupsClientProtocolsAndIgnoresPhysical(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []model.Result
		want string
	}{
		{name: "physical only", rows: []model.Result{{Collector: "physical"}}},
		{name: "one client protocol fails", rows: []model.Result{{Collector: "clients_ipv4"}, {Collector: "clients_ipv6", Err: errors.New("failed")}, {Collector: "physical"}}, want: `# HELP ikuai_exporter_metrics_collector_status
# TYPE ikuai_exporter_metrics_collector_status gauge
ikuai_exporter_metrics_collector_status{type="lanDevice"} 1
# HELP ikuai_up
# TYPE ikuai_up gauge
ikuai_up{id="host"} 0
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := prometheus.NewPedanticRegistry()
			r.MustRegister(NewLegacy(model.Snapshot{Results: tc.rows}))
			if err := testutil.GatherAndCompare(r, strings.NewReader(tc.want)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
