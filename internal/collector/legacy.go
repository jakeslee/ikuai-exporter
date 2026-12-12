package collector

import (
	"fmt"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"github.com/prometheus/client_golang/prometheus"
)

// Legacy exposes the original metric contract using only this scrape's REST
// data. It does not create a legacy API client or initiate additional requests.
type Legacy struct {
	snapshot    model.Snapshot
	definitions map[string]definition
}

func NewLegacy(snapshot model.Snapshot) *Legacy {
	c := &Legacy{snapshot: snapshot, definitions: map[string]definition{}}
	add := func(name, help string, kind prometheus.ValueType, labels ...string) {
		c.definitions[name] = definition{prometheus.NewDesc(name, help, labels, nil), kind}
	}
	g, k := prometheus.GaugeValue, prometheus.CounterValue
	add("ikuai_version", "IKuai version info", g, "version", "arch", "verstring")
	add("ikuai_cpu_usage_ratio", "IKuai CPU usage ratio", g, "id")
	add("ikuai_cpu_temperature", "", g)
	for _, name := range []string{"size", "usage", "cached", "buffers"} {
		add("ikuai_memory_"+name+"_bytes", "", g)
	}
	add("ikuai_device_info", "ikuai_device_info", g, "id", "mac", "hostname", "ip_addr", "comment", "ip_version")
	add("ikuai_device_count", "", g)
	add("ikuai_iface_info", "", g, "id", "interface", "comment", "internet", "parent_interface", "ip_addr")
	add("ikuai_up", "", g, "id")
	add("ikuai_uptime", "", k, "id")
	for _, dir := range []string{"send", "recv"} {
		add("ikuai_network_"+dir+"_bytes", "", k, "id")
		add("ikuai_network_"+dir+"_kbytes_per_second", "", g, "id")
	}
	add("ikuai_network_conn_count", "", g, "id")
	add("ikuai_exporter_metrics_collector_status", "", g, "type")
	return c
}
func (c *Legacy) Describe(out chan<- *prometheus.Desc) {
	for _, d := range c.definitions {
		out <- d.desc
	}
}
func (c *Legacy) Collect(out chan<- prometheus.Metric) {
	emit := func(s model.Sample) {
		d, ok := c.definitions[s.Name]
		if !ok {
			out <- prometheus.NewInvalidMetric(prometheus.NewDesc("ikuai_legacy_encoding_error", "Internal legacy snapshot encoding error.", nil, nil), fmt.Errorf("unknown compatibility metric %s", s.Name))
			return
		}
		m, err := prometheus.NewConstMetric(d.desc, d.kind, s.Value, s.Labels...)
		if err != nil {
			out <- prometheus.NewInvalidMetric(d.desc, err)
			return
		}
		out <- m
	}
	failed := map[string]bool{}
	for _, r := range c.snapshot.Results {
		name := ""
		switch r.Collector {
		case "system":
			name = "sysStat"
		case "interfaces":
			name = "interfaceInfo"
		case "clients_ipv4", "clients_ipv6":
			name = "lanDevice"
		default:
			continue // Physical interfaces have no original collector equivalent.
		}
		failed[name] = failed[name] || r.Err != nil || r.Truncated
		for _, s := range r.LegacySamples {
			emit(s)
		}
	}
	hostUp := 0.0
	for name, bad := range failed {
		status := 0.0
		if bad {
			status = 1
		} else {
			hostUp = 1
		}
		emit(model.Sample{Name: "ikuai_exporter_metrics_collector_status", Value: status, Labels: []string{name}})
	}
	if len(failed) > 0 {
		emit(model.Sample{Name: "ikuai_up", Value: hostUp, Labels: []string{"host"}})
	}
}
