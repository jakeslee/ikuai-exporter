package normalize

import (
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"strconv"
)

func System(s *ikuaiapi.System) ([]model.Sample, error) {
	b := new(builder)
	if s == nil {
		b.invalid("system")
		return b.done()
	}
	if s.Version == nil || s.Version.Version == "" {
		b.invalid("version")
	} else {
		v := s.Version
		b.add("ikuai_system_info", 1, v.Version, v.Arch, v.Sysbit, v.Model)
	}
	if len(s.CPU) == 0 {
		b.invalid("cpu")
	}
	for i, v := range s.CPU {
		cpu := "all"
		if i > 0 {
			cpu = strconv.Itoa(i - 1)
		}
		n, e := percent(v)
		if e != nil {
			b.invalid("cpu")
		} else {
			b.add("ikuai_system_cpu_usage_ratio", n, cpu)
		}
	}
	for i, v := range s.Frequency {
		// Some firmware leaves a core's frequency empty when unavailable.
		if v == "" {
			continue
		}
		n, e := strconv.ParseFloat(v, 64)
		if e != nil {
			b.invalid("frequency")
		} else {
			b.add("ikuai_system_cpu_frequency_hertz", n*1e6, strconv.Itoa(i))
		}
	}
	for i, v := range s.CPUTemp {
		if v == nil {
			b.invalid("temperature")
		} else {
			b.add("ikuai_system_temperature_celsius", *v, strconv.Itoa(i))
		}
	}
	if m := s.Memory; m == nil {
		b.invalid("memory")
	} else {
		// Interpret the documented KB using the KiB convention; verify against deployment hardware.
		b.number("ikuai_system_memory_total_bytes", m.Total, 1024)
		if m.Total != nil && m.Available != nil && *m.Available > *m.Total {
			b.invalid("memory available")
		} else {
			b.number("ikuai_system_memory_available_bytes", m.Available, 1024)
		}
		b.number("ikuai_system_memory_free_bytes", m.Free, 1024)
		b.number("ikuai_system_memory_cached_bytes", m.Cached, 1024)
		b.number("ikuai_system_memory_buffers_bytes", m.Buffers, 1024)
		if m.Total != nil && m.Available != nil && *m.Available <= *m.Total {
			b.add("ikuai_system_memory_used_bytes", float64(*m.Total-*m.Available)*1024)
		} else {
			b.invalid("memory used")
		}
	}
	b.number("ikuai_system_uptime_seconds", s.Uptime, 1)
	if s.OnlineUser == nil {
		b.invalid("online_user")
	} else {
		b.number("ikuai_system_online_clients", s.OnlineUser.Count, 1)
	}
	if n := s.Stream; n == nil {
		b.invalid("stream")
	} else {
		b.number("ikuai_system_transmit_bytes_total", n.TotalUp, 1)
		b.number("ikuai_system_receive_bytes_total", n.TotalDown, 1)
		b.number("ikuai_system_transmit_bytes_per_second", n.Upload, 1)
		b.number("ikuai_system_receive_bytes_per_second", n.Download, 1)
		b.number("ikuai_system_connections", n.ConnectNum, 1)
		b.number("ikuai_system_protocol_connections", n.TCPConnectNum, 1, "tcp")
		b.number("ikuai_system_protocol_connections", n.UDPConnectNum, 1, "udp")
		b.number("ikuai_system_protocol_connections", n.ICMPConnectNum, 1, "icmp")
	}
	return b.done()
}
