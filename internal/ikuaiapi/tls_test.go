package ikuaiapi

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTLSVerificationAndCustomCA(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"results":{"ether_info":{}}}`) }))
	defer s.Close()
	certFile := filepath.Join(t.TempDir(), "ca.pem")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
	if err := os.WriteFile(certFile, cert, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, ca     string
		insecure, ok bool
	}{
		{name: "verify by default"},
		{name: "explicit insecure", insecure: true, ok: true},
		{name: "custom CA", ca: certFile, ok: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(Config{URL: s.URL, CAFile: tc.ca, InsecureSkip: tc.insecure})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(c.Close)
			_, err = c.GetPhysical(context.Background(), "token")
			if (err == nil) != tc.ok {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestConfigValidation(t *testing.T) {
	for _, origin := range []string{"", "ftp://example.invalid", "http://user:secret@example.invalid", "http://example.invalid/subpath", "http://example.invalid?token=secret", "http://example.invalid#fragment"} {
		if _, err := New(Config{URL: origin}); err == nil {
			t.Errorf("accepted invalid origin")
		}
	}
	for _, cfg := range []Config{
		{URL: "http://example.invalid", Timeout: -1}, {URL: "http://example.invalid", Concurrency: -1},
		{URL: "http://example.invalid", MaxResponseBytes: -1}, {URL: "http://example.invalid", PageSize: -1},
		{URL: "http://example.invalid", MaxPages: -1}, {URL: "http://example.invalid", MaxClients: -1},
		{URL: "http://example.invalid", CAFile: "/nonexistent-private-location"},
	} {
		if _, err := New(cfg); err == nil {
			t.Fatal("accepted invalid limits or CA")
		}
	}
}
