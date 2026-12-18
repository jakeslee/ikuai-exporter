package normalize

import (
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"math"
	"testing"
)

func ptr[T any](v T) *T { return &v }
func systemFixture() *ikuaiapi.System {
	return &ikuaiapi.System{
		CPU: []string{"12.78%", "25%"}, CPUTemp: []*float64{ptr(62.0)}, Frequency: []string{"2000"},
		Memory: &ikuaiapi.Memory{Total: ptr(uint64(1024)), Available: ptr(uint64(512)), Free: ptr(uint64(256)), Cached: ptr(uint64(128)), Buffers: ptr(uint64(16))},
		Stream: &ikuaiapi.SystemStream{Upload: ptr(uint64(2406)), Download: ptr(uint64(2017)), TotalUp: ptr(uint64(100000)), TotalDown: ptr(uint64(200000)), ConnectNum: ptr(uint64(3)), TCPConnectNum: ptr(uint64(1)), UDPConnectNum: ptr(uint64(1)), ICMPConnectNum: ptr(uint64(1))},
		Uptime: ptr(uint64(99)), OnlineUser: &ikuaiapi.OnlineUser{Count: ptr(uint64(2))}, Version: &ikuaiapi.Version{Version: "4.0.test", Arch: "x86", Sysbit: "x64"},
	}
}
func sample(t *testing.T, ss []model.Sample, name string, labels ...string) float64 {
	t.Helper()
	for _, s := range ss {
		if s.Name != name || len(s.Labels) != len(labels) {
			continue
		}
		match := true
		for i := range labels {
			match = match && s.Labels[i] == labels[i]
		}
		if match {
			return s.Value
		}
	}
	t.Fatalf("missing %s %v", name, labels)
	return 0
}
func absent(t *testing.T, ss []model.Sample, name string) {
	t.Helper()
	for _, s := range ss {
		if s.Name == name {
			t.Fatalf("unexpected %s", name)
		}
	}
}
func TestSystemUnitsAndAggregate(t *testing.T) {
	ss, e := System(systemFixture())
	if e != nil {
		t.Fatal(e)
	}
	for _, tt := range []struct {
		name   string
		labels []string
		want   float64
	}{
		{"ikuai_system_cpu_usage_ratio", []string{"all"}, .1278}, {"ikuai_system_cpu_usage_ratio", []string{"0"}, .25},
		{"ikuai_system_memory_total_bytes", nil, 1048576}, {"ikuai_system_memory_used_bytes", nil, 524288},
		{"ikuai_system_cpu_frequency_hertz", []string{"0"}, 2e9}, {"ikuai_system_transmit_bytes_per_second", nil, 2406},
	} {
		if got := sample(t, ss, tt.name, tt.labels...); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("%s=%g want %g", tt.name, got, tt.want)
		}
	}
}
func TestSystemFrequencyPreservesCoreIndex(t *testing.T) {
	const metric = "ikuai_system_cpu_frequency_hertz"
	s := systemFixture()
	s.Frequency = []string{"", "1800"}
	ss, err := System(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := sample(t, ss, metric, "1"); got != 1.8e9 {
		t.Errorf("core 1 frequency = %g Hz, want 1.8e9", got)
	}
	for _, v := range ss {
		if v.Name == metric && v.Labels[0] == "0" {
			t.Error("unexpected frequency for core 0")
		}
	}
}

func TestSystemRejectsInvalidNonEmptyFrequency(t *testing.T) {
	for _, value := range []string{"bad", "NaN", "+Inf", "-1"} {
		t.Run(value, func(t *testing.T) {
			s := systemFixture()
			s.Frequency = []string{value}
			ss, err := System(s)
			if err == nil {
				t.Errorf("expected an error for frequency %q", value)
			}
			absent(t, ss, "ikuai_system_cpu_frequency_hertz")
		})
	}
}

func TestInvalidFieldsAreNotZeros(t *testing.T) {
	s := systemFixture()
	s.CPU = []string{"", "NaN%", "101%"}
	s.CPUTemp = nil
	s.Memory.Available = ptr(uint64(2048))
	s.Stream.TotalUp = nil
	ss, e := System(s)
	if e == nil {
		t.Fatal("expected invalid fields")
	}
	for _, name := range []string{"ikuai_system_cpu_usage_ratio", "ikuai_system_temperature_celsius", "ikuai_system_memory_used_bytes", "ikuai_system_memory_available_bytes", "ikuai_system_transmit_bytes_total"} {
		absent(t, ss, name)
	}
	if sample(t, ss, "ikuai_system_uptime_seconds") != 99 {
		t.Fatal("lost valid fields")
	}
}
func TestInterfaceUnknownStateAndPacketGate(t *testing.T) {
	data := &ikuaiapi.Interfaces{Streams: []ikuaiapi.InterfaceStream{{Interface: "lan1", ConnectNum: "--", Upload: ptr(uint64(1)), Download: ptr(uint64(2)), TotalUp: ptr(uint64(3)), TotalDown: ptr(uint64(4)), UpPackets: ptr(uint64(5))}}}
	ss, e := Interfaces(data, Options{})
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"ikuai_interface_check_success", "ikuai_interface_connections", "ikuai_interface_transmit_packets_total"} {
		absent(t, ss, name)
	}
	sample(t, ss, "ikuai_interface_transmit_bytes_total", "lan1")
}
func TestCheckTimestampAndDuplicateSafety(t *testing.T) {
	c := ikuaiapi.InterfaceCheck{Interface: "wan1", Result: "failed", Updated: "1700000000"}
	ss, e := Interfaces(&ikuaiapi.Interfaces{Checks: []ikuaiapi.InterfaceCheck{c, c}}, Options{})
	if e == nil {
		t.Fatal("duplicate not diagnosed")
	}
	if sample(t, ss, "ikuai_interface_check_success", "wan1") != 0 || sample(t, ss, "ikuai_interface_check_updated_timestamp_seconds", "wan1") != 1700000000 {
		t.Fatal("incorrect check semantics")
	}
}
func TestPhysicalSpeed(t *testing.T) {
	ss, e := Physical(map[string]ikuaiapi.Physical{"eth0": {Interface: "lan1", Link: ptr(1), Speed: ptr(1000.0)}})
	if e != nil {
		t.Fatal(e)
	}
	if sample(t, ss, "ikuai_physical_interface_speed_bytes_per_second", "eth0") != 125000000 {
		t.Fatal("speed conversion")
	}
}
func TestClientIdentityRateGateAndFilters(t *testing.T) {
	r := ikuaiapi.ClientRecord{IP: "192.0.2.1", MAC: "AA-BB-CC-DD-EE-FF", DisplayName: "example", Comment: "comment", TotalUp: ptr(uint64(100)), TotalDown: ptr(uint64(200)), Upload: ptr(uint64(30)), Download: ptr(uint64(40)), ConnectNum: ptr(uint64(0))}
	data := &ikuaiapi.Clients{Records: []ikuaiapi.ClientRecord{r, r}, Total: 1}
	ss, e := Clients(data, "4", Options{AllowIPs: []string{"192.0.2.0/24"}, AllowMACs: []string{"aa:bb:cc:dd:ee:ff"}})
	if e != nil {
		t.Fatal(e)
	}
	absent(t, ss, "ikuai_client_transmit_bytes_per_second")
	if len(ss) != 5 {
		t.Fatalf("dedup: %d", len(ss))
	}
	sample(t, ss, "ikuai_client_info", "4", "192.0.2.1", "aa:bb:cc:dd:ee:ff")
	r.IP = "2001:db8:0:0::1"
	data.Records = []ikuaiapi.ClientRecord{r}
	ss, e = Clients(data, "6", Options{IncludeDisplayName: true, IncludeComment: true})
	if e != nil {
		t.Fatal(e)
	}
	if sample(t, ss, "ikuai_client_transmit_bytes_per_second", "6", "2001:db8::1", "aa:bb:cc:dd:ee:ff") != 30 {
		t.Fatal("IPv6 rate")
	}
	sample(t, ss, "ikuai_client_info", "6", "2001:db8::1", "aa:bb:cc:dd:ee:ff", "example", "comment")
	ss, e = Clients(data, "6", Options{AllowIPs: []string{"2001:db8:1::/64"}})
	if e != nil {
		t.Fatal(e)
	}
	absent(t, ss, "ikuai_client_info")
	if sample(t, ss, "ikuai_clients_reported", "6") != 1 {
		t.Fatal("API total changed by filter")
	}
}
