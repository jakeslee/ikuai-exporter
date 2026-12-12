package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

func flags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()
	f := pflag.NewFlagSet("test", pflag.ContinueOnError)
	AddFlags(f)
	if err := f.Parse(args); err != nil {
		t.Fatal(err)
	}
	return f
}
func cleanEnv(t *testing.T) {
	t.Helper()
	for _, entry := range os.Environ() {
		name := strings.SplitN(entry, "=", 2)[0]
		if strings.HasPrefix(name, "IKUAI_") || name == "IK_URL" || name == "IK_USER" || name == "IK_PWD" {
			old := os.Getenv(name)
			os.Unsetenv(name)
			t.Cleanup(func() { os.Setenv(name, old) })
		}
	}
}
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Characterize the original Cobra/Viper pre-initialization algorithm and
// compare it against the new resolver rather than assuming alias precedence.
func TestLegacyMatchesOriginalViper(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		args []string
	}{
		{name: "defaults"},
		{name: "modern", env: map[string]string{"IKUAI_URL": "http://modern.test", "IKUAI_USERNAME": "modern", "IKUAI_PASSWORD": "secret", "IKUAI_TIMEOUT": "7", "IKUAI_MODULES": "sysStat,interfaceInfo", "IKUAI_INSECURE-SKIP": "false"}},
		{name: "aliases", env: map[string]string{"IK_URL": "http://alias.test", "IK_USER": "alias", "IK_PWD": "secret"}},
		{name: "modern before aliases", env: map[string]string{"IKUAI_URL": "http://modern.test", "IK_URL": "http://alias.test", "IKUAI_USERNAME": "modern", "IK_USER": "alias", "IKUAI_PASSWORD": "modern", "IK_PWD": "alias"}},
		{name: "empty modern falls back", env: map[string]string{"IKUAI_URL": "", "IK_URL": "http://alias.test", "IKUAI_USERNAME": "", "IK_USER": "alias"}},
		{name: "flags before env", env: map[string]string{"IKUAI_URL": "http://modern.test", "IK_URL": "http://alias.test", "IKUAI_TIMEOUT": "7"}, args: []string{"--url=http://flag.test", "--timeout=3", "--modules=sysStat", "--insecure-skip=false"}},
		{name: "explicit empty preserved", env: map[string]string{"IKUAI_URL": "http://modern.test", "IKUAI_MODULES": "sysStat"}, args: []string{"--url=", "--modules="}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			original := flags(t, tc.args...)
			v := viper.New()
			v.SetEnvPrefix("IKUAI")
			v.AutomaticEnv()
			_ = v.BindPFlags(original)
			_ = v.BindEnv("url", "IK_URL")
			_ = v.BindEnv("username", "IK_USER")
			_ = v.BindEnv("password", "IK_PWD")
			original.VisitAll(func(f *pflag.Flag) {
				if v.IsSet(f.Name) && v.GetString(f.Name) != "" {
					if err := original.Set(f.Name, v.GetString(f.Name)); err != nil {
						t.Fatal(err)
					}
				}
			})
			cfg, err := Load(flags(t, tc.args...))
			if err != nil {
				t.Fatal(err)
			}
			wantURL, _ := original.GetString("url")
			wantUser, _ := original.GetString("username")
			wantPassword, _ := original.GetString("password")
			wantTimeout, _ := original.GetInt("timeout")
			wantTLS, _ := original.GetBool("insecure-skip")
			wantModules, _ := original.GetStringSlice("modules")
			if cfg.APIVersion != "" || cfg.Legacy.URL != wantURL || cfg.Legacy.Username != wantUser || cfg.Legacy.Password != wantPassword || cfg.Legacy.Timeout != wantTimeout || cfg.Legacy.InsecureSkip != wantTLS || !reflect.DeepEqual(cfg.Legacy.Modules, wantModules) {
				t.Fatalf("legacy resolution diverged from original: got %+v (password omitted)", struct {
					URL, User string
					Timeout   int
					TLS       bool
					Modules   []string
				}{cfg.Legacy.URL, cfg.Legacy.Username, cfg.Legacy.Timeout, cfg.Legacy.InsecureSkip, cfg.Legacy.Modules})
			}
		})
	}
}

func TestAPIVersionExplicitPriority(t *testing.T) {
	cases := []struct {
		name, env, cli string
		setEnv, setCLI bool
		want           string
		fail           bool
	}{
		{name: "file selects v4", want: "v4"},
		{name: "empty env overrides file", setEnv: true, want: ""},
		{name: "empty CLI overrides v4 env", setEnv: true, env: "v4", setCLI: true, want: ""},
		{name: "CLI v4 overrides empty env", setEnv: true, setCLI: true, cli: "v4", want: "v4"},
		{name: "unknown rejected", setCLI: true, cli: "v5", fail: true},
		{name: "legacy is not a public version", setCLI: true, cli: "legacy", fail: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			p := writeConfig(t, "ikuai:\n  api_version: v4\n  url: http://router.test\n  token: example\n")
			args := []string{"--config.file=" + p}
			if tc.setEnv {
				t.Setenv("IKUAI_API_VERSION", tc.env)
			}
			if tc.setCLI {
				args = append(args, "--api-version="+tc.cli)
			}
			c, e := Load(flags(t, args...))
			if (e != nil) != tc.fail {
				t.Fatalf("error=%v", e)
			}
			if !tc.fail && c.APIVersion != tc.want {
				t.Fatalf("version=%q want=%q", c.APIVersion, tc.want)
			}
		})
	}
}

func TestV4DefaultsAndLegacyModuleMapping(t *testing.T) {
	cleanEnv(t)
	c, e := Load(flags(t, "--api-version=v4", "--url=http://router.test", "--token=example"))
	if e != nil {
		t.Fatal(e)
	}
	v := c.V4
	if !v.IncludeComment || v.IncludeDisplayName {
		t.Fatal("v4 should include comments but omit display names by default")
	}
	if v.InsecureSkip || v.RequestTimeout != 2*time.Second || v.ScrapeTimeout != 8*time.Second || v.APIConcurrency != 2 || v.MaxRequestsInFlight != 2 || v.PageSize != 500 || v.MaxPages != 20 || v.MaxClients != 10000 || v.ResponseMaxBytes != 16<<20 || !reflect.DeepEqual(v.Modules, []string{"system", "interfaces"}) {
		t.Fatal("incorrect v4 defaults")
	}
	c, e = Load(flags(t, "--api-version=v4", "--url=http://router.test", "--token=example", "--modules=sysStat,lanDevice,interfaceInfo,system", "--insecure-skip=false"))
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(c.V4.Modules, []string{"system", "clients_ipv4", "clients_ipv6", "interfaces"}) {
		t.Fatalf("modules=%v", c.V4.Modules)
	}
}

func TestV4CommentOverrides(t *testing.T) {
	cleanEnv(t)
	path := writeConfig(t, "clients:\n  include_comment: false\n")
	args := []string{"--api-version=v4", "--url=https://router.test", "--token=example", "--config.file=" + path}
	check := func(want bool, extra ...string) {
		t.Helper()
		cfg, err := Load(flags(t, append(args, extra...)...))
		if err != nil || cfg.V4.IncludeComment != want {
			t.Fatalf("include-comment = %v, want %v, error = %v", cfg.V4.IncludeComment, want, err)
		}
	}
	check(false)
	t.Setenv("IKUAI_INCLUDE_COMMENT", "true")
	check(true)
	check(false, "--include-comment=false")
	t.Setenv("IKUAI_INCLUDE_COMMENT", "false")
	check(false)
	check(true, "--include-comment")
}

func TestTokenNeverSelectsV4(t *testing.T) {
	cleanEnv(t)
	c, e := Load(flags(t, "--token=example", "--token-file=/missing", "--page-size=0"))
	if e != nil {
		t.Fatal(e)
	}
	if c.APIVersion != "" || len(c.Warnings) == 0 {
		t.Fatal("token must not change legacy selection")
	}
}

func TestV4RejectsInvalidConfiguration(t *testing.T) {
	for _, arg := range []string{"--url=", "--url=ftp://router.test", "--url=http://user:secret@router.test", "--url=http://router.test/api/v4.0", "--token=", "--token-file=/missing", "--request-timeout=0", "--scrape-timeout=1s", "--api-concurrency=0", "--max-requests-in-flight=0", "--page-size=0", "--max-pages=0", "--max-clients=0", "--response-max-bytes=0", "--modules=", "--modules=unknown", "--allow-ips=bad", "--allow-macs=bad"} {
		t.Run(arg, func(t *testing.T) {
			cleanEnv(t)
			_, e := Load(flags(t, "--api-version=v4", "--url=http://router.test", "--token=example", arg))
			if e == nil {
				t.Fatal("expected validation error")
			}
			if strings.Contains(e.Error(), "secret") || strings.Contains(e.Error(), "example") {
				t.Fatal("validation error leaked credential")
			}
		})
	}
	cleanEnv(t)
	if _, e := Load(flags(t, "--api-version=v4", "--token=example")); e == nil {
		t.Fatal("legacy default URL must not supply REST target")
	}
}

func TestYAMLAndEnvironmentOverrides(t *testing.T) {
	cleanEnv(t)
	p := writeConfig(t, "ikuai:\n  api_version: v4\n  url: http://file.test\n  token: example\n  request_timeout: 3s\n  tls:\n    insecure_skip_verify: true\nscrape:\n  timeout: 9s\n  api_concurrency: 4\ncollectors:\n  enabled: [system, physical]\nclients:\n  allow_ips: [192.0.2.0/24]\n  allow_macs: [AA-BB-CC-DD-EE-FF]\n  include_comment: true\nweb:\n  listen_address: ':9191'\n")
	t.Setenv("IKUAI_URL", "http://env.test")
	t.Setenv("IKUAI_API_CONCURRENCY", "3")
	c, e := Load(flags(t, "--config.file="+p, "--insecure-skip=false", "--api-concurrency=1"))
	if e != nil {
		t.Fatal(e)
	}
	if c.V4.URL != "http://env.test" || c.V4.InsecureSkip || c.V4.APIConcurrency != 1 || c.V4.RequestTimeout != 3*time.Second || c.ListenAddress != ":9191" || c.V4.AllowMACs[0] != "aa:bb:cc:dd:ee:ff" || !c.V4.IncludeComment {
		t.Fatal("incorrect YAML precedence")
	}
}

func TestStrictNewFieldParsing(t *testing.T) {
	for _, body := range []string{"ikuai:\n  api_version: v4\n  url: http://router.test\n  token: example\nclients:\n  include_comment: wat\n", "unknown: value\n", "ikuai: [broken\n", "---\n{}\n---\n{}\n"} {
		t.Run(body, func(t *testing.T) {
			cleanEnv(t)
			p := writeConfig(t, body)
			if _, e := Load(flags(t, "--config.file="+p)); e == nil {
				t.Fatal("expected parse error")
			}
		})
	}
}

func TestTokenEnvironment(t *testing.T) {
	cleanEnv(t)
	t.Setenv("IKUAI_TOKEN", "env-token")
	legacy, err := Load(flags(t))
	if err != nil || legacy.APIVersion != "" || legacy.V4.Token != "" {
		t.Fatal("IKUAI_TOKEN alone must not enable REST")
	}
	path := writeConfig(t, "ikuai:\n  api_version: v4\n  url: https://router.test\n  token: yaml-token\n")
	file := "--config.file=" + path
	cfg, err := Load(flags(t, file))
	if err != nil || cfg.V4.Token != "env-token" {
		t.Fatal("IKUAI_TOKEN must override the YAML token")
	}
	cfg, err = Load(flags(t, file, "--token=cli-token"))
	if err != nil || cfg.V4.Token != "cli-token" {
		t.Fatal("--token must override IKUAI_TOKEN")
	}
	t.Setenv("IKUAI_TOKEN_FILE", path)
	if _, err := Load(flags(t, file)); err == nil || strings.Contains(err.Error(), "env-token") {
		t.Fatal("conflicting token sources must fail without exposing the token")
	}
	t.Setenv("IKUAI_TOKEN_FILE", "")
	t.Setenv("IKUAI_TOKEN", "")
	if _, err := Load(flags(t, file)); err == nil {
		t.Fatal("empty IKUAI_TOKEN must not fall back to YAML")
	}
}

func TestTokenFileValidation(t *testing.T) {
	cleanEnv(t)
	tokenFile := filepath.Join(t.TempDir(), "token")
	if e := os.WriteFile(tokenFile, []byte("example\n"), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := Load(flags(t, "--api-version=v4", "--url=http://router.test", "--token-file="+tokenFile))
	if e != nil {
		t.Fatal(e)
	}
	if c.V4.Token != "" || c.V4.TokenFile != tokenFile {
		t.Fatal("must retain file path for per-scrape reload")
	}
}

func TestV4TimeoutAliasPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  map[string]string
		want time.Duration
	}{
		{name: "file", want: 3 * time.Second},
		{name: "legacy env over file", env: map[string]string{"IKUAI_TIMEOUT": "4"}, want: 4 * time.Second},
		{name: "new env over file", env: map[string]string{"IKUAI_REQUEST_TIMEOUT": "5s"}, want: 5 * time.Second},
		{name: "legacy CLI over new env", args: []string{"--timeout=6"}, env: map[string]string{"IKUAI_REQUEST_TIMEOUT": "5s"}, want: 6 * time.Second},
		{name: "canonical CLI wins", args: []string{"--timeout=6", "--request-timeout=7s"}, want: 7 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			p := writeConfig(t, "ikuai:\n  api_version: v4\n  url: http://router.test\n  token: example\n  request_timeout: 3s\n")
			args := append([]string{"--config.file=" + p}, tc.args...)
			cfg, e := Load(flags(t, args...))
			if e != nil {
				t.Fatal(e)
			}
			if cfg.V4.RequestTimeout != tc.want {
				t.Fatalf("timeout %s want %s", cfg.V4.RequestTimeout, tc.want)
			}
		})
	}
}

func TestReadTokenBoundedRegularFileAndSymlinkRotation(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadToken("", dir); err == nil {
		t.Fatal("directory accepted as token")
	}
	oversized := filepath.Join(dir, "oversized")
	if err := os.WriteFile(oversized, []byte(strings.Repeat("x", (64<<10)+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken("", oversized); err == nil {
		t.Fatal("oversized token accepted")
	}
	first, second, link := filepath.Join(dir, "first"), filepath.Join(dir, "second"), filepath.Join(dir, "token")
	for path, body := range map[string]string{first: "first-token\n", second: "second-token\n"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(first, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got, err := ReadToken("", link); err != nil || got != "first-token" {
		t.Fatalf("initial token read: %q %v", got, err)
	}
	replacement := filepath.Join(dir, "replacement")
	if err := os.Symlink(second, replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, link); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadToken("", link); err != nil || got != "second-token" {
		t.Fatalf("rotated token read: %q %v", got, err)
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken("", link); err == nil {
		t.Fatal("broken token symlink must fail, never reuse previous token")
	}
}

func TestLegacyMetricsConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, file, env, cli string
		want, fail           bool
	}{
		{name: "default on", want: true},
		{name: "file off", file: "false"},
		{name: "env off", env: "false"},
		{name: "env over file", file: "false", env: "true", want: true},
		{name: "CLI off", cli: "false"},
		{name: "CLI over env", env: "false", cli: "true", want: true},
		{name: "CLI false over file", file: "true", cli: "false"},
		{name: "invalid env", env: "invalid", fail: true},
		{name: "invalid file", file: "invalid", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			args := []string{"--api-version=v4", "--url=http://router.test", "--token=example"}
			if tc.file != "" {
				args = append(args, "--config.file="+writeConfig(t, "metrics:\n  legacy: "+tc.file+"\n"))
			}
			if tc.env != "" {
				t.Setenv("IKUAI_LEGACY_METRICS", tc.env)
			}
			if tc.cli != "" {
				args = append(args, "--legacy-metrics="+tc.cli)
			}
			c, err := Load(flags(t, args...))
			if (err != nil) != tc.fail {
				t.Fatalf("error = %v", err)
			}
			if err == nil && c.V4.LegacyMetrics != tc.want {
				t.Fatalf("legacy metrics = %v, want %v", c.V4.LegacyMetrics, tc.want)
			}
		})
	}
}
