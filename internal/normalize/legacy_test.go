package normalize

import (
	"testing"
	"time"

	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
)

func legacySample(t *testing.T, samples []model.Sample, name, id string) float64 {
	t.Helper()
	for _, s := range samples {
		if s.Name == name && (id == "" || (len(s.Labels) > 0 && s.Labels[0] == id)) {
			return s.Value
		}
	}
	t.Fatalf("missing %s %s", name, id)
	return 0
}
func TestLegacyInterfaceTimeAndMissingCheck(t *testing.T) {
	data := &ikuaiapi.Interfaces{
		Checks:  []ikuaiapi.InterfaceCheck{{Interface: "wan1", Result: "success", Updated: "75"}, {Interface: "wan2", Result: "failed", Updated: "50"}},
		Streams: []ikuaiapi.InterfaceStream{{Interface: "wan1", ConnectNum: "9"}, {Interface: "wan2", ConnectNum: "--"}, {Interface: "lan1", ConnectNum: "invalid"}, {Interface: "wan1"}},
	}
	samples := LegacyInterfaces(data, time.Unix(100, 0))
	for _, tc := range []struct {
		name, id string
		want     float64
	}{
		{"ikuai_uptime", "iface/wan1", 25}, {"ikuai_up", "iface/wan1", 1},
		{"ikuai_uptime", "iface/wan2", 0}, {"ikuai_up", "iface/wan2", 0},
		{"ikuai_uptime", "iface/lan1", 0}, {"ikuai_up", "iface/lan1", 1},
		{"ikuai_network_conn_count", "iface/wan1", 9}, {"ikuai_network_conn_count", "iface/wan2", 0},
	} {
		if got := legacySample(t, samples, tc.name, tc.id); got != tc.want {
			t.Fatalf("%s %s=%v want %v", tc.name, tc.id, got, tc.want)
		}
	}
	seen := map[string]bool{}
	for _, s := range samples {
		key := s.Name + "/" + s.Labels[0]
		if seen[key] {
			t.Fatalf("duplicate %s", key)
		}
		seen[key] = true
	}
}
func TestLegacyClientsFilteringAndIPOnlyDedup(t *testing.T) {
	n := uint64(3)
	data := &ikuaiapi.Clients{Total: 3, Records: []ikuaiapi.ClientRecord{
		{IP: "192.0.2.1", MAC: "02:00:00:00:00:01", DisplayName: "first", Comment: "office", TotalUp: &n},
		{IP: "192.0.2.1", MAC: "02:00:00:00:00:02", DisplayName: "second", TotalUp: &n},
		{IP: "192.0.2.2", MAC: "02:00:00:00:00:03", TotalUp: &n},
	}}
	for _, opts := range []Options{{}, {AllowIPs: []string{"192.0.2.1/32"}}, {AllowIPs: []string{"192.0.2.1"}, AllowMACs: []string{"02:00:00:00:00:02"}}} {
		samples := LegacyClients(data, "4", opts)
		infos := map[string][]string{}
		for _, s := range samples {
			if s.Name == "ikuai_device_info" {
				if _, ok := infos[s.Labels[0]]; ok {
					t.Fatal("duplicate old id")
				}
				infos[s.Labels[0]] = s.Labels
			}
			if s.Name == "ikuai_network_recv_bytes" {
				t.Fatal("missing field became zero")
			}
		}
		want := 2
		if len(opts.AllowIPs) > 0 {
			want = 1
		}
		if len(infos) != want {
			t.Fatalf("info count=%d want=%d", len(infos), want)
		}
		labels := infos["device/192.0.2.1"]
		if len(opts.AllowMACs) > 0 {
			if labels[2] != "second" {
				t.Fatal("filter must precede dedup")
			}
		} else if labels[2] != "first" || labels[4] != "office" {
			t.Fatal("old metadata labels must be retained")
		}
	}
}
