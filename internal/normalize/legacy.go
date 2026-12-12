package normalize

import (
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
)

// LegacySystem preserves the original exporter's raw units and CPU indexes.
// Missing values are omitted; compatibility must not manufacture router data.
func LegacySystem(s *ikuaiapi.System) []model.Sample {
	b := new(builder)
	if s == nil {
		return nil
	}
	if v := s.Version; v != nil {
		b.add("ikuai_version", 1, v.Version, v.Arch, v.Verstring)
	}
	if len(s.CPUTemp) > 0 && s.CPUTemp[0] != nil {
		b.add("ikuai_cpu_temperature", *s.CPUTemp[0])
	}
	for i, raw := range s.CPU {
		if n, err := percent(raw); err == nil {
			b.add("ikuai_cpu_usage_ratio", n, "core/"+strconv.Itoa(i))
		}
	}
	if m := s.Memory; m != nil {
		b.number("ikuai_memory_size_bytes", m.Total, 1)
		if m.Total != nil && m.Available != nil && *m.Available <= *m.Total {
			b.add("ikuai_memory_usage_bytes", float64(*m.Total-*m.Available))
		}
		b.number("ikuai_memory_cached_bytes", m.Cached, 1)
		b.number("ikuai_memory_buffers_bytes", m.Buffers, 1)
	}
	if s.OnlineUser != nil {
		b.number("ikuai_device_count", s.OnlineUser.Count, 1)
	}
	b.number("ikuai_uptime", s.Uptime, 1, "host")
	if s.Stream != nil {
		n := s.Stream
		legacyNetwork(b, "host", n.TotalUp, n.TotalDown, n.Upload, n.Download, n.ConnectNum)
	}
	return b.samples
}

func legacyNetwork(b *builder, id string, up, down, upload, download, connections *uint64) {
	b.number("ikuai_network_send_bytes", up, 1, id)
	b.number("ikuai_network_recv_bytes", down, 1, id)
	// Names are historical: the original exporter passed through raw API rates.
	b.number("ikuai_network_send_kbytes_per_second", upload, 1, id)
	b.number("ikuai_network_recv_kbytes_per_second", download, 1, id)
	b.number("ikuai_network_conn_count", connections, 1, id)
}

// LegacyInterfaces intentionally retains the original check defaults and
// now-updatetime calculation. Only the modern metric describes a timestamp.
func LegacyInterfaces(data *ikuaiapi.Interfaces, now time.Time) []model.Sample {
	if data == nil {
		return nil
	}
	b := new(builder)
	checks := map[string]ikuaiapi.InterfaceCheck{}
	for _, c := range data.Checks {
		checks[c.Interface] = c
	}
	seen := map[string]bool{}
	for _, s := range data.Streams {
		if s.Interface == "" || seen[s.Interface] {
			continue
		}
		seen[s.Interface] = true
		c, hasCheck := checks[s.Interface]
		up, uptime := 1.0, 0.0
		if hasCheck {
			if c.Result != "success" {
				up = 0
			} else if updated, err := strconv.ParseInt(c.Updated, 10, 64); err == nil && updated >= 0 && updated <= now.Unix() {
				uptime = float64(now.Unix() - updated)
			}
		}
		id := "iface/" + s.Interface
		b.add("ikuai_iface_info", 1, id, s.Interface, s.Comment, c.Internet, c.ParentInterface, s.IP)
		b.add("ikuai_up", up, id)
		b.add("ikuai_uptime", uptime, id)
		// The original exporter uses zero for unavailable/invalid connection counts.
		conn, err := strconv.ParseUint(s.ConnectNum, 10, 64)
		if err != nil {
			conn = 0
		}
		legacyNetwork(b, id, s.TotalUp, s.TotalDown, s.Upload, s.Download, &conn)
	}
	return b.samples
}

// LegacyClients keeps the original IP-only identity and full metadata labels.
// Allowlist filtering still applies to both output formats.
func LegacyClients(data *ikuaiapi.Clients, version string, opts Options) []model.Sample {
	if data == nil {
		return nil
	}
	b := new(builder)
	seen := map[string]bool{}
	for _, c := range data.Records {
		ip, err := netip.ParseAddr(c.IP)
		if err != nil || (version == "4") != ip.Is4() {
			continue
		}
		mac := ""
		if c.MAC != "" {
			m, err := net.ParseMAC(c.MAC)
			if err != nil {
				continue
			}
			mac = m.String()
		}
		if !allowIP(ip, opts.AllowIPs) || !allowMAC(mac, opts.AllowMACs) {
			continue
		}
		if seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		id := "device/" + c.IP
		b.add("ikuai_device_info", 1, id, c.MAC, c.DisplayName, c.IP, c.Comment, version)
		legacyNetwork(b, id, c.TotalUp, c.TotalDown, c.Upload, c.Download, c.ConnectNum)
	}
	return b.samples
}
