// Package scrape orchestrates one bounded collection and preserves only health timestamps.
package scrape

import (
	"context"
	"errors"
	"github.com/jakeslee/ikuai-exporter/internal/ikuaiapi"
	"github.com/jakeslee/ikuai-exporter/internal/model"
	"github.com/jakeslee/ikuai-exporter/internal/normalize"
	"sort"
	"sync"
	"time"
)

type Scraper struct {
	Client      *ikuaiapi.Client
	Modules     []string
	Options     normalize.Options
	mu          sync.Mutex
	lastSuccess map[string]time.Time
}

func (s *Scraper) Run(ctx context.Context, token string, tokenErr error) model.Snapshot {
	out := make(chan model.Result, len(s.Modules))
	var wg sync.WaitGroup
	for _, module := range s.Modules {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			start := time.Now()
			r := model.Result{Collector: name, Err: tokenErr}
			if r.Err == nil {
				switch name {
				case "system":
					data, e := s.Client.GetSystem(ctx, token)
					r.Err = e
					if e == nil {
						r.Samples, r.Err = normalize.System(data)
						if s.Options.LegacyMetrics {
							r.LegacySamples = normalize.LegacySystem(data)
						}
					}
				case "interfaces":
					data, e := s.Client.GetInterfaces(ctx, token)
					r.Err = e
					if e == nil {
						r.Samples, r.Err = normalize.Interfaces(data, s.Options)
						if s.Options.LegacyMetrics {
							r.LegacySamples = normalize.LegacyInterfaces(data, start)
						}
					}
				case "physical":
					data, e := s.Client.GetPhysical(ctx, token)
					r.Err = e
					if e == nil {
						r.Samples, r.Err = normalize.Physical(data)
					}
				case "clients_ipv4", "clients_ipv6":
					version := "4"
					if name == "clients_ipv6" {
						version = "6"
					}
					data, e := s.Client.GetClients(ctx, token, version)
					r.Err = e
					if e == nil {
						r.Samples, r.Err = normalize.Clients(data, version, s.Options)
						if s.Options.LegacyMetrics {
							r.LegacySamples = normalize.LegacyClients(data, version, s.Options)
						}
					}
				default:
					r.Err = errors.New("unknown collector")
				}
			}
			r.Truncated = errors.Is(r.Err, ikuaiapi.ErrTruncated)
			r.Duration = time.Since(start)
			s.mu.Lock()
			if s.lastSuccess == nil {
				s.lastSuccess = map[string]time.Time{}
			}
			if r.Err == nil {
				s.lastSuccess[name] = time.Now()
			}
			r.LastSuccess = s.lastSuccess[name]
			s.mu.Unlock()
			out <- r
		}(module)
	}
	wg.Wait()
	close(out)
	snapshot := model.Snapshot{}
	for r := range out {
		snapshot.Results = append(snapshot.Results, r)
	}
	sort.Slice(snapshot.Results, func(i, j int) bool { return snapshot.Results[i].Collector < snapshot.Results[j].Collector })
	return snapshot
}
