/*
Copyright © 2026 Jakes Lee
*/
package cmd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jakeslee/ikuai"
	"github.com/jakeslee/ikuai-exporter/internal/config"
	"github.com/jakeslee/ikuai-exporter/internal/server"
	"github.com/jakeslee/ikuai-exporter/pkg"
	"github.com/jakeslee/ikuai-exporter/pkg/version"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

func newServerCommand() *cobra.Command {
	command := &cobra.Command{Use: "server", Short: "Run metrics endpoint", Args: cobra.NoArgs}
	config.AddFlags(command.Flags())
	command.RunE = func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cmd.Flags())
		if err != nil {
			return err
		}
		level, err := logrus.ParseLevel(cfg.Level)
		if err != nil {
			return errors.New("invalid log level")
		}
		logrus.SetLevel(level)
		for _, warning := range cfg.Warnings {
			logrus.Warn(warning)
		}
		handler, err := newHandler(cfg)
		if err != nil {
			return err
		}
		listener, err := net.Listen("tcp", cfg.ListenAddress)
		if err != nil {
			return errors.New("cannot bind exporter listen address")
		}
		defer listener.Close()
		fields := logrus.Fields{"listen_address": listener.Addr().String()}
		if cfg.APIVersion == "" {
			fields["api_mode"] = "legacy"
		} else {
			fields["api_version"] = "v4"
		}
		logrus.WithFields(fields).Infof("iKuai exporter %v started", version.Version())
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx, listener, handler)
	}
	return command
}

// newHandler selects exactly one backend once, before accepting requests.
func newHandler(cfg config.Config) (http.Handler, error) {
	var metrics http.Handler
	if cfg.APIVersion == "v4" {
		handler, err := server.NewV4Handler(cfg.V4)
		if err != nil {
			return nil, err
		}
		metrics = handler
	} else if cfg.APIVersion == "" {
		opts := cfg.Legacy
		pkg.InstallLegacyLogRedaction()
		client := ikuai.NewV4(strings.TrimSpace(opts.URL), opts.Username, opts.Password, opts.InsecureSkip, true)
		// SDK Debug logs authentication headers and bodies and must never be enabled.
		client.SetTimeout(time.Duration(opts.Timeout) * time.Second)
		registry := prometheus.NewRegistry()
		registry.MustRegister(pkg.NewIKuaiExporter(client, opts.Modules))
		metrics = promhttp.HandlerFor(registry, promhttp.HandlerOpts{Registry: registry})
	} else {
		return nil, errors.New("api-version must be empty or v4")
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", metrics)
	healthy := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	}
	mux.HandleFunc("/healthz", healthy)
	mux.HandleFunc("/readyz", healthy)
	return mux, nil
}

func serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	stopped := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := srv.Shutdown(shutdownCtx); err != nil {
				_ = srv.Close()
			}
		case <-stopped:
		}
	}()
	err := srv.Serve(listener)
	close(stopped)
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
