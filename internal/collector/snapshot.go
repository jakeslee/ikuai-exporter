// Package collector encodes normalized snapshots. It never calls the router.
package collector

import (
	"fmt"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"github.com/jakeslee/ikuai-exporter/internal/normalize"
	"github.com/prometheus/client_golang/prometheus"
)

type definition struct {
	desc *prometheus.Desc
	kind prometheus.ValueType
}
type Collector struct {
	snapshot    model.Snapshot
	definitions map[string]definition
}

func New(snapshot model.Snapshot, opts normalize.Options) *Collector {
	c := &Collector{snapshot: snapshot, definitions: map[string]definition{}}
	add := func(name, help string, kind prometheus.ValueType, labels ...string) {
		c.definitions[name] = definition{prometheus.NewDesc(name, help, labels, nil), kind}
	}
	g, k := prometheus.GaugeValue, prometheus.CounterValue
	add("ikuai_system_info", "Router firmware information.", g, "version", "arch", "sysbit", "model")
	add("ikuai_system_cpu_usage_ratio", "CPU usage fraction; all is the aggregate, numbered CPUs are cores.", g, "cpu")
	add("ikuai_system_cpu_frequency_hertz", "CPU core frequency in hertz.", g, "cpu")
	add("ikuai_system_temperature_celsius", "Reported sensor temperature in degrees Celsius.", g, "sensor")
	for _, v := range []string{"total", "available", "used", "free", "cached", "buffers"} {
		add("ikuai_system_memory_"+v+"_bytes", "Router "+v+" memory in bytes (API KB interpreted as KiB).", g)
	}
	add("ikuai_system_uptime_seconds", "Router uptime in seconds.", g)
	add("ikuai_system_connections", "Current router connection count.", g)
	add("ikuai_system_protocol_connections", "Current router connections by protocol.", g, "protocol")
	add("ikuai_system_online_clients", "Router-reported online client count.", g)
	for _, entity := range []string{"system", "interface", "client"} {
		var labels []string
		switch entity {
		case "interface":
			labels = []string{"interface"}
		case "client":
			labels = []string{"ip_version", "ip", "mac"}
		}
		for _, direction := range []string{"transmit", "receive"} {
			prefix := "ikuai_" + entity + "_" + direction
			add(prefix+"_bytes_total", "Cumulative "+direction+" bytes in the router API's observation scope; resets are preserved.", k, labels...)
			add(prefix+"_bytes_per_second", "Current "+direction+" rate in bytes per second in the router API's observation scope.", g, labels...)
		}
	}
	ifaceLabels := []string{"interface", "parent_interface", "internet", "ip"}
	if opts.IncludeComment {
		ifaceLabels = append(ifaceLabels, "comment")
	}
	add("ikuai_interface_info", "Logical interface information.", g, ifaceLabels...)
	add("ikuai_interface_check_success", "Latest reported logical interface check: 1 successful, 0 failed; absent when not checked.", g, "interface")
	add("ikuai_interface_check_updated_timestamp_seconds", "Router-reported interface check update time, Unix seconds; not link uptime.", g, "interface")
	add("ikuai_interface_connections", "Current interface connections; absent when unavailable.", g, "interface")
	add("ikuai_physical_interface_info", "Physical network device information.", g, "device", "interface", "driver", "type", "model")
	add("ikuai_physical_interface_link_up", "Physical network link state.", g, "device")
	add("ikuai_physical_interface_speed_bytes_per_second", "Negotiated physical link speed in bytes per second.", g, "device")
	clientLabels := []string{"ip_version", "ip", "mac"}
	infoLabels := append([]string(nil), clientLabels...)
	if opts.IncludeDisplayName {
		infoLabels = append(infoLabels, "display_name")
	}
	if opts.IncludeComment {
		infoLabels = append(infoLabels, "comment")
	}
	add("ikuai_client_info", "Online client address record; separate IPv4 and IPv6 identities.", g, infoLabels...)
	add("ikuai_client_connections", "Current connections for an online client address record.", g, clientLabels...)
	add("ikuai_clients_reported", "API-reported address record count before allowlist filtering, after complete pagination.", g, "ip_version")
	add("ikuai_scrape_success", "Whether every enabled collector completed successfully.", g)
	add("ikuai_collector_success", "Whether a collector returned valid, complete data.", g, "collector")
	add("ikuai_collector_duration_seconds", "Collector duration including API queue and pagination.", g, "collector")
	add("ikuai_collector_truncated", "Whether pagination was truncated by a local resource limit.", g, "collector")
	add("ikuai_collector_last_success_timestamp_seconds", "Most recent complete successful collection time, Unix seconds.", g, "collector")
	return c
}
func (c *Collector) Describe(out chan<- *prometheus.Desc) {
	for _, d := range c.definitions {
		out <- d.desc
	}
}
func (c *Collector) Collect(out chan<- prometheus.Metric) {
	emit := func(s model.Sample) {
		d, ok := c.definitions[s.Name]
		if !ok {
			out <- prometheus.NewInvalidMetric(prometheus.NewDesc("ikuai_encoding_error", "Internal snapshot encoding error.", nil, nil), fmt.Errorf("unknown metric %s", s.Name))
			return
		}
		m, e := prometheus.NewConstMetric(d.desc, d.kind, s.Value, s.Labels...)
		if e != nil {
			out <- prometheus.NewInvalidMetric(d.desc, e)
			return
		}
		out <- m
	}
	success := 1.0
	for _, r := range c.snapshot.Results {
		good := 1.0
		if r.Err != nil {
			good = 0
			success = 0
		}
		truncated := 0.0
		if r.Truncated {
			truncated = 1
			good = 0
			success = 0
		}
		for _, s := range r.Samples {
			emit(s)
		}
		emit(model.Sample{Name: "ikuai_collector_success", Value: good, Labels: []string{r.Collector}})
		emit(model.Sample{Name: "ikuai_collector_duration_seconds", Value: r.Duration.Seconds(), Labels: []string{r.Collector}})
		emit(model.Sample{Name: "ikuai_collector_truncated", Value: truncated, Labels: []string{r.Collector}})
		if !r.LastSuccess.IsZero() {
			emit(model.Sample{Name: "ikuai_collector_last_success_timestamp_seconds", Value: float64(r.LastSuccess.Unix()), Labels: []string{r.Collector}})
		}
	}
	emit(model.Sample{Name: "ikuai_scrape_success", Value: success})
}
