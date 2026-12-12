// Package ikuaiapi implements the read-only monitoring subset of iKuai's REST v4 API.
package ikuaiapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config controls per-request resources. The concurrency limit is shared by all scrapes.
type Config struct {
	URL                            string
	Timeout                        time.Duration
	InsecureSkip                   bool
	CAFile                         string
	Concurrency                    int
	MaxResponseBytes               int64
	PageSize, MaxPages, MaxClients int
	// Observe is called once per attempted HTTP request, using bounded endpoint/result labels.
	// Implementations must support concurrent calls. Queue cancellation produces no observation.
	Observe func(endpoint, result string, duration time.Duration)
}

type Client struct {
	origin *url.URL
	http   *http.Client
	slots  chan struct{}
	cfg    Config
}

func New(cfg Config) (*Client, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("API URL must be an HTTP(S) origin without credentials, query or path")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Second
	}
	if cfg.Concurrency == 0 {
		cfg.Concurrency = 2
	}
	if cfg.MaxResponseBytes == 0 {
		cfg.MaxResponseBytes = 16 << 20
	}
	if cfg.PageSize == 0 {
		cfg.PageSize = 500
	}
	if cfg.MaxPages == 0 {
		cfg.MaxPages = 20
	}
	if cfg.MaxClients == 0 {
		cfg.MaxClients = 10000
	}
	if cfg.Timeout < 0 || cfg.Concurrency < 1 || cfg.MaxResponseBytes < 1 || cfg.MaxResponseBytes == int64(^uint64(0)>>1) || cfg.PageSize < 1 || cfg.MaxPages < 1 || cfg.MaxClients < 1 {
		return nil, errors.New("API resource limits must be positive")
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureSkip} // Explicit opt-in, verified by default.
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, errors.New("cannot read API CA file")
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("API CA file contains no certificates")
		}
		tlsCfg.RootCAs = roots
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsCfg
	transport.MaxConnsPerHost = cfg.Concurrency
	transport.MaxIdleConnsPerHost = cfg.Concurrency
	transport.ResponseHeaderTimeout = cfg.Timeout
	return &Client{
		origin: u, slots: make(chan struct{}, cfg.Concurrency), cfg: cfg,
		http: &http.Client{Transport: transport, Timeout: cfg.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// Close releases idle transport resources; active requests are canceled by their contexts.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) get(ctx context.Context, token, endpoint string, query url.Values, out any, validate ...func() bool) (err error) {
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return &Error{Endpoint: endpoint, Kind: "auth_error"}
	}
	select {
	case <-ctx.Done():
		return contextError(endpoint, ctx.Err())
	case c.slots <- struct{}{}:
	}
	defer func() { <-c.slots }()
	if ctx.Err() != nil {
		return contextError(endpoint, ctx.Err())
	}
	requestCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	u := *c.origin
	u.Path = "/api/v4.0/monitoring/" + endpoint
	u.RawPath = ""
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return protocolError(endpoint)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	started := time.Now()
	defer func() {
		if c.cfg.Observe != nil {
			result := "success"
			var apiErr *Error
			if errors.As(err, &apiErr) {
				result = apiErr.Kind
			} else if err != nil {
				result = "protocol_error"
			}
			c.cfg.Observe(endpoint, result, time.Since(started))
		}
	}()
	resp, err := c.http.Do(req)
	if err != nil {
		if requestCtx.Err() != nil {
			return contextError(endpoint, requestCtx.Err())
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return contextError(endpoint, context.DeadlineExceeded)
		}
		return &Error{Endpoint: endpoint, Kind: "transport_error"}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := "http_error"
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			kind = "auth_error"
		}
		return &Error{Endpoint: endpoint, Kind: kind, StatusCode: resp.StatusCode}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxResponseBytes+1))
	if readErr != nil {
		if requestCtx.Err() != nil {
			return contextError(endpoint, requestCtx.Err())
		}
		var netErr net.Error
		if errors.As(readErr, &netErr) && netErr.Timeout() {
			return contextError(endpoint, context.DeadlineExceeded)
		}
		return &Error{Endpoint: endpoint, Kind: "transport_error"}
	}
	if int64(len(body)) > c.cfg.MaxResponseBytes {
		return &Error{Endpoint: endpoint, Kind: "body_too_large"}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return protocolError(endpoint)
	}
	for _, valid := range validate {
		if !valid() {
			return protocolError(endpoint)
		}
	}
	return nil
}

func contextError(endpoint string, cause error) error {
	kind := "canceled"
	if errors.Is(cause, context.DeadlineExceeded) {
		kind = "timeout"
	}
	return &Error{Endpoint: endpoint, Kind: kind, cause: cause}
}
