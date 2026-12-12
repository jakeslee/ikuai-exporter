// Package server serves the explicit REST v4 path without touching the legacy client.
package server

import (
	"context"
	"errors"
	"github.com/jakeslee/ikuai-exporter/internal/collector"
	"github.com/jakeslee/ikuai-exporter/internal/config"
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/normalize"
	"github.com/jakeslee/ikuai-exporter/internal/scrape"
	"github.com/jakeslee/ikuai-exporter/pkg/version"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	"math"
	"net/http"
	"strconv"
	"time"
)

func NewV4Handler(cfg config.V4) (http.Handler, error) {
	if cfg.ScrapeTimeout <= 0 || cfg.MaxRequestsInFlight <= 0 {
		return nil, errors.New("invalid scrape limits")
	}
	self := prometheus.NewRegistry()
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "ikuai_api_requests_total", Help: "Actual REST API requests by endpoint and bounded result category."}, []string{"endpoint", "result"})
	durations := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "ikuai_api_request_duration_seconds", Help: "REST API request duration in seconds.", Buckets: prometheus.DefBuckets}, []string{"endpoint"})
	build := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "ikuai_exporter_build_info", Help: "Exporter binary version information."}, []string{"version"})
	build.WithLabelValues(version.Version()).Set(1)
	self.MustRegister(requests, durations, build, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	api, e := ikuaiapi.New(ikuaiapi.Config{URL: cfg.URL, Timeout: cfg.RequestTimeout, InsecureSkip: cfg.InsecureSkip, CAFile: cfg.CAFile, Concurrency: cfg.APIConcurrency, MaxResponseBytes: cfg.ResponseMaxBytes, PageSize: cfg.PageSize, MaxPages: cfg.MaxPages, MaxClients: cfg.MaxClients, Observe: func(endpoint, result string, d time.Duration) {
		requests.WithLabelValues(endpoint, result).Inc()
		durations.WithLabelValues(endpoint).Observe(d.Seconds())
	}})
	if e != nil {
		return nil, e
	}
	opts := normalize.Options{LegacyMetrics: cfg.LegacyMetrics, IncludeDisplayName: cfg.IncludeDisplayName, IncludeComment: cfg.IncludeComment, AllowIPs: cfg.AllowIPs, AllowMACs: cfg.AllowMACs}
	runner := &scrape.Scraper{Client: api, Modules: append([]string(nil), cfg.Modules...), Options: opts}
	active := make(chan struct{}, cfg.MaxRequestsInFlight)
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	}
	mux.HandleFunc("/healthz", health)
	mux.HandleFunc("/readyz", health)
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			http.Error(w, "too many concurrent scrapes", http.StatusServiceUnavailable)
			return
		}
		budget := cfg.ScrapeTimeout
		if n, e := strconv.ParseFloat(r.Header.Get("X-Prometheus-Scrape-Timeout-Seconds"), 64); e == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 {
			seconds := n - 0.5
			if seconds <= 0 {
				budget = 0
			} else if seconds < budget.Seconds() {
				budget = time.Duration(seconds * float64(time.Second))
			}
		}
		// Bound output too: a slow reader must not retain every scrape slot forever.
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(time.Now().Add(budget + 500*time.Millisecond))
		defer controller.SetWriteDeadline(time.Time{})
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		token, tokenErr := readToken(cfg)
		snapshot := runner.Run(ctx, token, tokenErr)
		for _, result := range snapshot.Results {
			if result.Err != nil && r.Context().Err() == nil {
				logrus.WithField("collector", result.Collector).WithError(result.Err).Warn("v4 collection failed")
			}
		}
		registry := prometheus.NewRegistry()
		if e := registry.Register(collector.New(snapshot, opts)); e != nil {
			http.Error(w, "metric registration failed", http.StatusInternalServerError)
			return
		}
		if cfg.LegacyMetrics {
			if e := registry.Register(collector.NewLegacy(snapshot)); e != nil {
				http.Error(w, "metric registration failed", http.StatusInternalServerError)
				return
			}
		}
		promhttp.HandlerFor(prometheus.Gatherers{registry, self}, promhttp.HandlerOpts{}).ServeHTTP(w, r)
	})
	return mux, nil
}
func readToken(cfg config.V4) (string, error) {
	return config.ReadToken(cfg.Token, cfg.TokenFile)
}
