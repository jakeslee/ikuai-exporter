package normalize

import (
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"sort"
	"strconv"
)

func Interfaces(data *ikuaiapi.Interfaces, opts Options) ([]model.Sample, error) {
	b := new(builder)
	if data == nil {
		b.invalid("interfaces")
		return b.done()
	}
	checks := make(map[string]ikuaiapi.InterfaceCheck)
	streams := make(map[string]ikuaiapi.InterfaceStream)
	for _, c := range data.Checks {
		if c.Interface == "" {
			b.invalid("interface name")
			continue
		}
		if _, ok := checks[c.Interface]; ok {
			b.invalid("duplicate interface check")
			continue
		}
		checks[c.Interface] = c
	}
	for _, s := range data.Streams {
		if s.Interface == "" {
			b.invalid("interface name")
			continue
		}
		if _, ok := streams[s.Interface]; ok {
			b.invalid("duplicate interface stream")
			continue
		}
		streams[s.Interface] = s
	}
	names := map[string]bool{}
	for k := range checks {
		names[k] = true
	}
	for k := range streams {
		names[k] = true
	}
	keys := make([]string, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, name := range keys {
		c, hasCheck := checks[name]
		s, hasStream := streams[name]
		ip, comment := c.IP, c.Comment
		if hasStream {
			ip = s.IP
			if s.Comment != "" {
				comment = s.Comment
			}
		}
		labels := []string{name, c.ParentInterface, c.Internet, ip}
		if opts.IncludeComment {
			labels = append(labels, comment)
		}
		b.add("ikuai_interface_info", 1, labels...)
		if hasCheck {
			switch c.Result {
			case "success":
				b.add("ikuai_interface_check_success", 1, name)
			case "failed":
				b.add("ikuai_interface_check_success", 0, name)
			default:
				b.invalid("interface check result")
			}
			n, err := strconv.ParseUint(c.Updated, 10, 64)
			if err != nil {
				b.invalid("interface check timestamp")
			} else {
				b.add("ikuai_interface_check_updated_timestamp_seconds", float64(n), name)
			}
		}
		if hasStream {
			b.number("ikuai_interface_transmit_bytes_total", s.TotalUp, 1, name)
			b.number("ikuai_interface_receive_bytes_total", s.TotalDown, 1, name)
			b.number("ikuai_interface_transmit_bytes_per_second", s.Upload, 1, name)
			b.number("ikuai_interface_receive_bytes_per_second", s.Download, 1, name)
			if s.ConnectNum != "--" {
				n, err := strconv.ParseUint(s.ConnectNum, 10, 64)
				if err != nil {
					b.invalid("interface connections")
				} else {
					b.add("ikuai_interface_connections", float64(n), name)
				}
			}
			// Packet fields are withheld until their cumulative/reset semantics are verified.
		}
	}
	return b.done()
}

func Physical(data map[string]ikuaiapi.Physical) ([]model.Sample, error) {
	b := new(builder)
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, device := range keys {
		p := data[device]
		if device == "" {
			b.invalid("physical device")
			continue
		}
		b.add("ikuai_physical_interface_info", 1, device, p.Interface, p.Driver, p.Type, p.Model)
		if p.Link == nil || (*p.Link != 0 && *p.Link != 1) {
			b.invalid("physical link")
		} else {
			b.add("ikuai_physical_interface_link_up", float64(*p.Link), device)
		}
		if p.Speed == nil {
			b.invalid("physical speed")
		} else {
			b.add("ikuai_physical_interface_speed_bytes_per_second", *p.Speed*125000, device)
		}
	}
	return b.done()
}
