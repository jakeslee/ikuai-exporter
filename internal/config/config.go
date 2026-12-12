// Package config resolves the preserved legacy startup contract and explicit v4 configuration.
package config

import (
	"bytes"
	"crypto/x509"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jakeslee/ikuai-exporter/cmd/options"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

// V4 contains settings for the explicit REST API path. TokenFile is read per scrape.
type V4 struct {
	LegacyMetrics                                                       bool
	URL, Token, TokenFile, CAFile                                       string
	InsecureSkip                                                        bool
	RequestTimeout, ScrapeTimeout                                       time.Duration
	APIConcurrency, MaxRequestsInFlight, PageSize, MaxPages, MaxClients int
	ResponseMaxBytes                                                    int64
	Modules, AllowIPs, AllowMACs                                        []string
	IncludeDisplayName, IncludeComment                                  bool
}

type Config struct {
	APIVersion, ListenAddress, Level string
	Legacy                           options.ServerOptions
	V4                               V4
	Warnings                         []string
}

// AddFlags retains every original server flag and adds opt-in configuration.
func AddFlags(f *pflag.FlagSet) {
	d := options.NewServerOptions()
	f.String("url", d.URL, "iKuai URL")
	f.StringP("username", "u", d.Username, "iKuai username (legacy API)")
	f.StringP("password", "p", d.Password, "iKuai password (legacy API)")
	f.Bool("insecure-skip", d.InsecureSkip, "Skip certificate verification (legacy default true; v4 default false)")
	f.Int("timeout", d.Timeout, "API request timeout in seconds")
	f.StringSlice("modules", d.Modules, "Enabled collectors (legacy defaults sysStat,lanDevice,interfaceInfo; v4 defaults system,interfaces)")
	f.StringP("level", "l", d.Level, "Log level")
	f.String("config.file", "", "Explicit YAML configuration file")
	f.String("api-version", "", "API version: empty preserves the legacy API; v4 enables REST")
	f.String("token", "", "REST token without the Bearer prefix (env IKUAI_TOKEN), mutually exclusive with token-file")
	f.String("token-file", "", "REST token file reloaded each scrape (env IKUAI_TOKEN_FILE)")
	f.Bool("legacy-metrics", true, "Also expose original metrics from REST data (v4 only)")
	f.String("ca-file", "", "PEM certificate authority file for REST TLS")
	f.Duration("request-timeout", 2*time.Second, "REST request timeout")
	f.Duration("scrape-timeout", 8*time.Second, "REST scrape timeout")
	f.Int("api-concurrency", 2, "Maximum concurrent REST requests across scrapes")
	f.Int("max-requests-in-flight", 2, "Maximum concurrent REST scrapes")
	f.Int64("response-max-bytes", 16<<20, "Maximum REST response body bytes")
	f.Int("page-size", 500, "REST clients per page")
	f.Int("max-pages", 20, "Maximum pages per client protocol")
	f.Int("max-clients", 10000, "Maximum clients per protocol")
	f.StringSlice("allow-ips", nil, "Allowed client IP addresses or CIDRs")
	f.StringSlice("allow-macs", nil, "Allowed client MAC addresses")
	f.Bool("include-display-name", false, "Include client display names in info metrics")
	f.Bool("include-comment", true, "Include client and interface comments in v4 info metrics")
	f.String("web.listen-address", ":9090", "Exporter HTTP listen address")
}

var fileKeys = map[string]bool{
	"metrics.legacy":    true,
	"ikuai.api_version": true, "ikuai.url": true, "ikuai.username": true, "ikuai.password": true,
	"ikuai.token": true, "ikuai.token_file": true, "ikuai.tls.insecure_skip_verify": true,
	"ikuai.tls.ca_file": true, "ikuai.request_timeout": true, "ikuai.timeout": true,
	"scrape.timeout": true, "scrape.api_concurrency": true, "scrape.response_max_bytes": true,
	"collectors.enabled": true, "clients.page_size": true, "clients.max_pages": true,
	"clients.max_clients": true, "clients.allow_ips": true, "clients.allow_macs": true,
	"clients.include_display_name": true, "clients.include_comment": true,
	"web.listen_address": true, "web.max_requests_in_flight": true, "log.level": true,
}

type resolver struct {
	flags *pflag.FlagSet
	file  map[string]any
	old   *viper.Viper
}

func readFile(path string) (map[string]any, error) {
	out := map[string]any{}
	if path == "" {
		return out, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read configuration file")
	}
	var document map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&document); err != nil {
		return nil, errors.New("invalid YAML configuration")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("configuration must contain exactly one YAML document")
	}
	var flatten func(string, map[string]any) error
	flatten = func(prefix string, values map[string]any) error {
		for key, value := range values {
			if prefix != "" {
				key = prefix + "." + key
			}
			if child, ok := value.(map[string]any); ok {
				if err := flatten(key, child); err != nil {
					return err
				}
			} else {
				if !fileKeys[key] {
					return errors.New("unknown configuration field")
				}
				out[key] = value
			}
		}
		return nil
	}
	if err := flatten("", document); err != nil {
		return nil, err
	}
	return out, nil
}

func (r resolver) oldExplicit(name string) bool { return r.flags.Changed(name) || r.old.IsSet(name) }
func (r resolver) oldValue(name, fileKey string, fallback any) any {
	if r.oldExplicit(name) {
		return r.old.Get(name)
	}
	if value, ok := r.file[fileKey]; ok {
		return value
	}
	return fallback
}
func (r resolver) value(flag, env, fileKey string, fallback any) any {
	if r.flags.Changed(flag) {
		return r.flags.Lookup(flag).Value.String()
	}
	if value, ok := os.LookupEnv(env); ok {
		return value
	}
	if value, ok := r.file[fileKey]; ok {
		return value
	}
	return fallback
}
func stringValue(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	s, ok := value.(string)
	if !ok {
		return "", errors.New("must be a string")
	}
	return s, nil
}
func listValue(value any) ([]string, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case []string:
		return append([]string{}, v...), nil
	case []any:
		out := make([]string, len(v))
		for i, item := range v {
			s, err := stringValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = s
		}
		return out, nil
	case string:
		// pflag.StringSlice serializes changed values with surrounding brackets.
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			v = v[1 : len(v)-1]
		}
		if v == "" {
			return []string{}, nil
		}
		out, err := csv.NewReader(strings.NewReader(v)).Read()
		return out, err
	default:
		return nil, errors.New("must be a string list")
	}
}
func boolValue(value any) (bool, error) {
	if b, ok := value.(bool); ok {
		return b, nil
	}
	s, e := stringValue(value)
	if e != nil {
		return false, e
	}
	return strconv.ParseBool(s)
}
func intValue(value any) (int64, error) {
	switch n := value.(type) {
	case int:
		return int64(n), nil
	case int64:
		return n, nil
	case string:
		return strconv.ParseInt(n, 10, 64)
	default:
		return 0, errors.New("must be an integer")
	}
}
func durationValue(value any) (time.Duration, error) {
	if d, ok := value.(time.Duration); ok {
		return d, nil
	}
	s, e := stringValue(value)
	if e != nil {
		return 0, e
	}
	return time.ParseDuration(s)
}

// Load resolves flags before any network client is created. Explicit empty API
// version values override lower priority sources, unlike legacy Viper fields.
func Load(f *pflag.FlagSet) (Config, error) {
	c := Config{Legacy: *options.NewServerOptions()}
	path, _ := f.GetString("config.file")
	file, err := readFile(path)
	if err != nil {
		return c, err
	}
	old := viper.New()
	old.SetEnvPrefix("IKUAI")
	old.AutomaticEnv()
	if err = old.BindPFlags(f); err != nil {
		return c, err
	}
	_ = old.BindEnv("url", "IK_URL")
	_ = old.BindEnv("username", "IK_USER")
	_ = old.BindEnv("password", "IK_PWD")
	r := resolver{f, file, old}
	c.APIVersion, err = stringValue(r.value("api-version", "IKUAI_API_VERSION", "ikuai.api_version", ""))
	if err != nil || (c.APIVersion != "" && c.APIVersion != "v4") {
		return c, errors.New("api-version must be empty or v4")
	}
	// Errors identify fields, never their values (which may contain secrets).
	var parseErr error
	str := func(dst *string, name string, value any) {
		v, e := stringValue(value)
		if e != nil {
			parseErr = fmt.Errorf("invalid %s: expected string", name)
		}
		*dst = v
	}
	integer := func(dst *int, name string, value any) {
		v, e := intValue(value)
		if e != nil || int64(int(v)) != v {
			parseErr = fmt.Errorf("invalid %s: expected integer", name)
		}
		*dst = int(v)
	}
	boolean := func(dst *bool, name string, value any) {
		v, e := boolValue(value)
		if e != nil {
			parseErr = fmt.Errorf("invalid %s: expected boolean", name)
		}
		*dst = v
	}
	list := func(dst *[]string, name string, value any) {
		v, e := listValue(value)
		if e != nil {
			parseErr = fmt.Errorf("invalid %s: expected string list", name)
		}
		*dst = v
	}
	duration := func(dst *time.Duration, name string, value any) {
		v, e := durationValue(value)
		if e != nil {
			parseErr = fmt.Errorf("invalid %s: expected duration", name)
		}
		*dst = v
	}
	str(&c.ListenAddress, "web.listen-address", r.value("web.listen-address", "IKUAI_WEB_LISTEN_ADDRESS", "web.listen_address", ":9090"))
	str(&c.Level, "level", r.oldValue("level", "log.level", c.Legacy.Level))
	c.Legacy.Level = c.Level
	str(&c.Legacy.URL, "url", r.oldValue("url", "ikuai.url", c.Legacy.URL))
	str(&c.Legacy.Username, "username", r.oldValue("username", "ikuai.username", c.Legacy.Username))
	str(&c.Legacy.Password, "password", r.oldValue("password", "ikuai.password", c.Legacy.Password))
	if c.APIVersion == "" {
		integer(&c.Legacy.Timeout, "timeout", r.oldValue("timeout", "ikuai.timeout", c.Legacy.Timeout))
		boolean(&c.Legacy.InsecureSkip, "insecure-skip", r.oldValue("insecure-skip", "ikuai.tls.insecure_skip_verify", c.Legacy.InsecureSkip))
		list(&c.Legacy.Modules, "modules", r.oldValue("modules", "collectors.enabled", c.Legacy.Modules))
		if token, _ := stringValue(r.value("token", "IKUAI_TOKEN", "ikuai.token", "")); token != "" {
			c.Warnings = append(c.Warnings, "REST token is unused in legacy API mode")
		}
		if tokenFile, _ := stringValue(r.value("token-file", "IKUAI_TOKEN_FILE", "ikuai.token_file", "")); tokenFile != "" {
			c.Warnings = append(c.Warnings, "REST token file is unused in legacy API mode")
		}
		for _, module := range c.Legacy.Modules {
			if module != "sysStat" && module != "lanDevice" && module != "interfaceInfo" {
				c.Warnings = append(c.Warnings, "Unknown legacy modules retain the existing filter/fallback behavior")
				break
			}
		}
		return c, parseErr
	}
	v := &c.V4
	boolean(&v.LegacyMetrics, "legacy-metrics", r.value("legacy-metrics", "IKUAI_LEGACY_METRICS", "metrics.legacy", true))
	// A legacy default router address must never implicitly select a REST target.
	str(&v.URL, "url", r.oldValue("url", "ikuai.url", ""))
	str(&v.Token, "token", r.value("token", "IKUAI_TOKEN", "ikuai.token", ""))
	str(&v.TokenFile, "token-file", r.value("token-file", "IKUAI_TOKEN_FILE", "ikuai.token_file", ""))
	str(&v.CAFile, "ca-file", r.value("ca-file", "IKUAI_CA_FILE", "ikuai.tls.ca_file", ""))
	insecure := r.oldValue("insecure-skip", "ikuai.tls.insecure_skip_verify", false)
	if !r.oldExplicit("insecure-skip") {
		if value, ok := os.LookupEnv("IKUAI_INSECURE_SKIP"); ok {
			insecure = value
		}
	}
	boolean(&v.InsecureSkip, "insecure-skip", insecure)
	requestValue := r.value("request-timeout", "IKUAI_REQUEST_TIMEOUT", "ikuai.request_timeout", 2*time.Second)
	// Preserve explicit old --timeout, including over lower-priority new env/file
	// defaults. The canonical new CLI flag wins when both CLI names are set.
	_, requestEnvSet := os.LookupEnv("IKUAI_REQUEST_TIMEOUT")
	if !f.Changed("request-timeout") && (f.Changed("timeout") || (!requestEnvSet && r.oldExplicit("timeout"))) {
		var timeout int
		integer(&timeout, "timeout", r.old.Get("timeout"))
		requestValue = time.Duration(timeout) * time.Second
	}
	duration(&v.RequestTimeout, "request-timeout", requestValue)
	duration(&v.ScrapeTimeout, "scrape-timeout", r.value("scrape-timeout", "IKUAI_SCRAPE_TIMEOUT", "scrape.timeout", 8*time.Second))
	integer(&v.APIConcurrency, "api-concurrency", r.value("api-concurrency", "IKUAI_API_CONCURRENCY", "scrape.api_concurrency", 2))
	integer(&v.MaxRequestsInFlight, "max-requests-in-flight", r.value("max-requests-in-flight", "IKUAI_MAX_REQUESTS_IN_FLIGHT", "web.max_requests_in_flight", 2))
	integer(&v.PageSize, "page-size", r.value("page-size", "IKUAI_PAGE_SIZE", "clients.page_size", 500))
	integer(&v.MaxPages, "max-pages", r.value("max-pages", "IKUAI_MAX_PAGES", "clients.max_pages", 20))
	integer(&v.MaxClients, "max-clients", r.value("max-clients", "IKUAI_MAX_CLIENTS", "clients.max_clients", 10000))
	v.ResponseMaxBytes, err = intValue(r.value("response-max-bytes", "IKUAI_RESPONSE_MAX_BYTES", "scrape.response_max_bytes", int64(16<<20)))
	if err != nil {
		parseErr = errors.New("invalid response-max-bytes: expected integer")
	}
	list(&v.Modules, "modules", r.oldValue("modules", "collectors.enabled", []string{"system", "interfaces"}))
	list(&v.AllowIPs, "allow-ips", r.value("allow-ips", "IKUAI_ALLOW_IPS", "clients.allow_ips", nil))
	list(&v.AllowMACs, "allow-macs", r.value("allow-macs", "IKUAI_ALLOW_MACS", "clients.allow_macs", nil))
	boolean(&v.IncludeDisplayName, "include-display-name", r.value("include-display-name", "IKUAI_INCLUDE_DISPLAY_NAME", "clients.include_display_name", false))
	boolean(&v.IncludeComment, "include-comment", r.value("include-comment", "IKUAI_INCLUDE_COMMENT", "clients.include_comment", true))
	if r.oldExplicit("username") || r.oldExplicit("password") || file["ikuai.username"] != nil || file["ikuai.password"] != nil {
		c.Warnings = append(c.Warnings, "Legacy username/password are unused in API v4 mode")
	}
	if parseErr != nil {
		return c, parseErr
	}
	v.URL = strings.TrimSpace(v.URL)
	v.Token = strings.TrimSpace(v.Token)
	if err := v.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

func (v *V4) Validate() error {
	u, err := url.Parse(v.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("v4 url must be an explicit HTTP(S) origin without credentials, query or path")
	}
	if (v.Token == "") == (v.TokenFile == "") {
		return errors.New("v4 requires exactly one of token (IKUAI_TOKEN) or token-file (IKUAI_TOKEN_FILE)")
	}
	if _, err := ReadToken(v.Token, v.TokenFile); err != nil {
		return err
	}

	if v.CAFile != "" {
		pem, err := os.ReadFile(v.CAFile)
		if err != nil {
			return errors.New("cannot read ca-file")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return errors.New("ca-file contains no valid certificates")
		}
	}
	if v.RequestTimeout <= 0 || v.ScrapeTimeout <= 0 || v.RequestTimeout > v.ScrapeTimeout {
		return errors.New("timeouts must be positive and request-timeout must not exceed scrape-timeout")
	}
	if v.APIConcurrency <= 0 || v.MaxRequestsInFlight <= 0 || v.PageSize <= 0 || v.MaxPages <= 0 || v.MaxClients <= 0 || v.ResponseMaxBytes <= 0 {
		return errors.New("v4 concurrency, pagination and response limits must be positive")
	}
	modules := make([]string, 0, len(v.Modules))
	seen := map[string]bool{}
	for _, name := range v.Modules {
		mapped := []string{name}
		switch name {
		case "sysStat":
			mapped = []string{"system"}
		case "interfaceInfo":
			mapped = []string{"interfaces"}
		case "lanDevice":
			mapped = []string{"clients_ipv4", "clients_ipv6"}
		case "system", "interfaces", "clients_ipv4", "clients_ipv6", "physical":
		default:
			return errors.New("unknown v4 module")
		}
		for _, m := range mapped {
			if !seen[m] {
				modules = append(modules, m)
				seen[m] = true
			}
		}
	}
	if len(modules) == 0 {
		return errors.New("v4 requires at least one module")
	}
	v.Modules = modules
	for _, ip := range v.AllowIPs {
		if net.ParseIP(ip) == nil {
			if _, _, err := net.ParseCIDR(ip); err != nil {
				return errors.New("invalid client IP allowlist")
			}
		}
	}
	for i, mac := range v.AllowMACs {
		addr, err := net.ParseMAC(mac)
		if err != nil {
			return errors.New("invalid client MAC allowlist")
		}
		v.AllowMACs[i] = addr.String()
	}
	return nil
}

// ReadToken snapshots one bounded token. Symlinks are supported for projected
// secrets, but directories and special files (including FIFOs) are rejected.
func ReadToken(token, tokenFile string) (string, error) {
	const maxTokenBytes = 64 << 10
	if tokenFile != "" {
		info, err := os.Stat(tokenFile)
		if err != nil {
			return "", errors.New("cannot stat token-file")
		}
		if !info.Mode().IsRegular() {
			return "", errors.New("token-file must be a regular file")
		}
		if info.Size() > maxTokenBytes {
			return "", errors.New("token-file exceeds size limit")
		}
		file, err := openTokenFile(tokenFile)
		if err != nil {
			return "", errors.New("cannot read token-file")
		}
		defer file.Close()
		info, err = file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("token-file must be a regular file")
		}
		data, err := io.ReadAll(io.LimitReader(file, maxTokenBytes+1))
		if err != nil {
			return "", errors.New("cannot read token-file")
		}
		if len(data) > maxTokenBytes {
			return "", errors.New("token-file exceeds size limit")
		}
		token = string(data)
	}
	if len(token) > maxTokenBytes {
		return "", errors.New("token exceeds size limit")
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return "", errors.New("missing or invalid API token")
	}
	return token, nil
}
