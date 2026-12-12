package ikuaiapi

import "context"

type Interfaces struct {
	Checks  []InterfaceCheck  `json:"iface_check"`
	Streams []InterfaceStream `json:"iface_stream"`
}

type InterfaceCheck struct {
	Interface       string `json:"interface"`
	ParentInterface string `json:"parent_interface"`
	IP              string `json:"ip_addr"`
	Internet        string `json:"internet"`
	Updated         string `json:"updatetime"`
	Result          string `json:"result"`
	Comment         string `json:"comment"`
}

type InterfaceStream struct {
	Interface   string  `json:"interface"`
	IP          string  `json:"ip_addr"`
	Comment     string  `json:"comment"`
	ConnectNum  string  `json:"connect_num"`
	Upload      *uint64 `json:"upload"`
	Download    *uint64 `json:"download"`
	TotalUp     *uint64 `json:"total_up"`
	TotalDown   *uint64 `json:"total_down"`
	UpPackets   *uint64 `json:"uppacked"`
	DownPackets *uint64 `json:"downpacked"`
	UpDropped   *uint64 `json:"updropped"`
	DownDropped *uint64 `json:"downdropped"`
}

type Physical struct {
	Driver    string   `json:"driver"`
	Type      string   `json:"type"`
	Model     string   `json:"model"`
	Interface string   `json:"interface"`
	Link      *int     `json:"link"`
	Speed     *float64 `json:"speed"`
}

func (c *Client) GetInterfaces(ctx context.Context, token string) (*Interfaces, error) {
	var response struct {
		Results *Interfaces `json:"results"`
	}
	if err := c.get(ctx, token, "interfaces-status", nil, &response, func() bool {
		return response.Results != nil && response.Results.Checks != nil && response.Results.Streams != nil
	}); err != nil {
		return nil, err
	}
	return response.Results, nil
}

func (c *Client) GetPhysical(ctx context.Context, token string) (map[string]Physical, error) {
	var response struct {
		Results *struct {
			Physical map[string]Physical `json:"ether_info"`
		} `json:"results"`
	}
	if err := c.get(ctx, token, "interfaces-physical", nil, &response, func() bool { return response.Results != nil && response.Results.Physical != nil }); err != nil {
		return nil, err
	}
	return response.Results.Physical, nil
}
