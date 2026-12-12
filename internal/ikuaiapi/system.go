package ikuaiapi

import "context"

// System preserves API units. Conversion and metric validation belong to normalization.
type System struct {
	CPU        []string      `json:"cpu"`
	CPUTemp    []*float64    `json:"cputemp"`
	Frequency  []string      `json:"freq"`
	Memory     *Memory       `json:"memory"`
	Stream     *SystemStream `json:"stream"`
	OnlineUser *OnlineUser   `json:"online_user"`
	Uptime     *uint64       `json:"uptime"`
	Version    *Version      `json:"verinfo"`
}

type Memory struct {
	Total     *uint64 `json:"total"`
	Available *uint64 `json:"available"`
	Free      *uint64 `json:"free"`
	Cached    *uint64 `json:"cached"`
	Buffers   *uint64 `json:"buffers"`
	Used      string  `json:"used"`
}

type SystemStream struct {
	Upload         *uint64 `json:"upload"`
	Download       *uint64 `json:"download"`
	TotalUp        *uint64 `json:"total_up"`
	TotalDown      *uint64 `json:"total_down"`
	ConnectNum     *uint64 `json:"connect_num"`
	TCPConnectNum  *uint64 `json:"tcp_connect_num"`
	UDPConnectNum  *uint64 `json:"udp_connect_num"`
	ICMPConnectNum *uint64 `json:"icmp_connect_num"`
}

type OnlineUser struct {
	Count *uint64 `json:"count"`
}

type Version struct {
	Verstring string `json:"verstring"`
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	Sysbit    string `json:"sysbit"`
	Model     string `json:"modelname"`
}

func (c *Client) GetSystem(ctx context.Context, token string) (*System, error) {
	var response struct {
		Results *struct {
			System *System `json:"sysinfo"`
		} `json:"results"`
	}
	if err := c.get(ctx, token, "system", nil, &response, func() bool { return response.Results != nil && response.Results.System != nil }); err != nil {
		return nil, err
	}
	return response.Results.System, nil
}
