package normalize

import (
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"net"
	"net/netip"
	"strings"
)

func Clients(data *ikuaiapi.Clients, ipVersion string, opts Options) ([]model.Sample, error) {
	b := new(builder)
	if data == nil {
		b.invalid("clients")
		return b.done()
	}
	seen := map[string]bool{}
	for _, c := range data.Records {
		ip, e := netip.ParseAddr(c.IP)
		if e != nil || (ipVersion == "4") != ip.Is4() {
			b.invalid("client IP")
			continue
		}
		mac := ""
		if c.MAC != "" {
			m, err := net.ParseMAC(c.MAC)
			if err != nil {
				b.invalid("client MAC")
				continue
			}
			mac = m.String()
		}
		if !allowIP(ip, opts.AllowIPs) || !allowMAC(mac, opts.AllowMACs) {
			continue
		}
		id := ipVersion + "/" + ip.String() + "/" + mac
		if seen[id] {
			continue
		}
		seen[id] = true
		labels := []string{ipVersion, ip.String(), mac}
		info := append([]string(nil), labels...)
		if opts.IncludeDisplayName {
			info = append(info, c.DisplayName)
		}
		if opts.IncludeComment {
			info = append(info, c.Comment)
		}
		b.add("ikuai_client_info", 1, info...)
		b.number("ikuai_client_transmit_bytes_total", c.TotalUp, 1, labels...)
		b.number("ikuai_client_receive_bytes_total", c.TotalDown, 1, labels...)
		b.number("ikuai_client_connections", c.ConnectNum, 1, labels...)
		// IPv4 online-client rate units are not specified by the current API contract.
		if ipVersion == "6" {
			b.number("ikuai_client_transmit_bytes_per_second", c.Upload, 1, labels...)
			b.number("ikuai_client_receive_bytes_per_second", c.Download, 1, labels...)
		}
	}
	if data.Total < 0 {
		b.invalid("client total")
	} else {
		b.add("ikuai_clients_reported", float64(data.Total), ipVersion)
	}
	return b.done()
}
func allowIP(ip netip.Addr, list []string) bool {
	if len(list) == 0 {
		return true
	}
	for _, s := range list {
		if a, e := netip.ParseAddr(s); e == nil && a == ip {
			return true
		}
		if p, e := netip.ParsePrefix(s); e == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}
func allowMAC(mac string, list []string) bool {
	if len(list) == 0 {
		return true
	}
	for _, s := range list {
		if m, e := net.ParseMAC(s); e == nil && strings.EqualFold(mac, m.String()) {
			return true
		}
	}
	return false
}
