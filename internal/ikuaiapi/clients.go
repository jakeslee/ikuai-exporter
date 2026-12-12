package ikuaiapi

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// ClientRecord unifies protocol metadata only; numeric values retain native units.
type ClientRecord struct {
	ID          *uint64 `json:"id"`
	IP          string  `json:"ip_addr"`
	MAC         string  `json:"mac"`
	DisplayName string  `json:"-"`
	Interface   string  `json:"interface"`
	Comment     string  `json:"comment"`
	VLANID      *uint64 `json:"vlan_id"`
	ConnectNum  *uint64 `json:"connect_num"`
	Upload      *uint64 `json:"upload"`
	Download    *uint64 `json:"download"`
	TotalUp     *uint64 `json:"total_up"`
	TotalDown   *uint64 `json:"total_down"`
}

// Uncollected fields such as signal are intentionally omitted: firmware can
// return different JSON types for them without affecting collected metrics.
type ipv4Client struct {
	ClientRecord
	Hostname string `json:"hostname"`
}

type ipv6Client struct {
	ClientRecord
	Termname string `json:"termname"`
}

type Clients struct {
	Records []ClientRecord
	Total   int
}

type clientPage[T any] struct {
	Results *struct {
		Total *int `json:"total"`
		Data  []T  `json:"data"`
	} `json:"results"`
}

// GetClients returns only a complete bounded result. Failed pagination never leaks partial rows.
func (c *Client) GetClients(ctx context.Context, token, ipVersion string) (*Clients, error) {
	endpoint := ""
	switch ipVersion {
	case "4", "ipv4":
		ipVersion = "ipv4"
		endpoint = "clients-online"
	case "6", "ipv6":
		ipVersion = "ipv6"
		endpoint = "clients-ip6-online"
	default:
		return nil, &Error{Endpoint: "clients", Kind: "invalid_ip_version"}
	}
	out := &Clients{Records: make([]ClientRecord, 0)}
	seen := make(map[string]struct{})
	for page := 1; page <= c.cfg.MaxPages; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(c.cfg.PageSize)}, "order": {"asc"}, "order_by": {"id"}}
		var records []ClientRecord
		var total int
		if ipVersion == "ipv4" {
			var p clientPage[ipv4Client]
			if err := c.get(ctx, token, endpoint, query, &p, func() bool {
				return p.Results != nil && p.Results.Total != nil && *p.Results.Total >= 0 && p.Results.Data != nil
			}); err != nil {
				return nil, err
			}
			total = *p.Results.Total
			for _, r := range p.Results.Data {
				r.DisplayName = r.Hostname
				records = append(records, r.ClientRecord)
			}
		} else {
			var p clientPage[ipv6Client]
			if err := c.get(ctx, token, endpoint, query, &p, func() bool {
				return p.Results != nil && p.Results.Total != nil && *p.Results.Total >= 0 && p.Results.Data != nil
			}); err != nil {
				return nil, err
			}
			total = *p.Results.Total
			for _, r := range p.Results.Data {
				r.DisplayName = r.Termname
				records = append(records, r.ClientRecord)
			}
		}
		out.Total = total
		before := len(out.Records)
		for _, r := range records {
			key := clientKey(r)
			if _, ok := seen[key]; ok {
				continue
			}
			if len(out.Records) >= c.cfg.MaxClients {
				return nil, ErrTruncated
			}
			seen[key] = struct{}{}
			out.Records = append(out.Records, r)
		}
		if len(out.Records) >= total {
			return out, nil
		}
		if len(out.Records) == before {
			return nil, &Error{Endpoint: endpoint, Kind: "pagination_no_progress"}
		}
		if len(out.Records) >= c.cfg.MaxClients {
			return nil, ErrTruncated
		}
	}
	return nil, ErrTruncated
}

// Paging progress is based on entity identity, so repeated records with changed counters
// cannot trick the client into believing that the router advanced the page.
func clientKey(r ClientRecord) string {
	ip := strings.TrimSpace(r.IP)
	if parsed, err := netip.ParseAddr(ip); err == nil {
		ip = parsed.Unmap().String()
	}
	mac := strings.ToLower(strings.TrimSpace(r.MAC))
	if parsed, err := net.ParseMAC(mac); err == nil {
		mac = parsed.String()
	}
	if ip != "" {
		return ip + "\x00" + mac
	}
	if r.ID != nil {
		return fmt.Sprintf("id:%d", *r.ID)
	}
	return "missing-identity"
}
