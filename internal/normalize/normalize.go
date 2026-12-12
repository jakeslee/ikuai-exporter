// Package normalize interprets API quantities without performing network I/O.
package normalize

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/jakeslee/ikuai-exporter/internal/model"
)

type Options struct {
	LegacyMetrics                      bool
	IncludeDisplayName, IncludeComment bool
	AllowIPs, AllowMACs                []string
}

type builder struct {
	samples []model.Sample
	errs    []error
}

func (b *builder) add(name string, value float64, labels ...string) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		b.invalid(name)
		return
	}
	b.samples = append(b.samples, model.Sample{Name: name, Value: value, Labels: labels})
}
func (b *builder) invalid(field string) {
	b.errs = append(b.errs, fmt.Errorf("invalid or missing %s", field))
}
func (b *builder) number(name string, value *uint64, scale float64, labels ...string) {
	if value == nil {
		b.invalid(name)
		return
	}
	b.add(name, float64(*value)*scale, labels...)
}
func (b *builder) done() ([]model.Sample, error) { return b.samples, errors.Join(b.errs...) }
func percent(value string) (float64, error) {
	value = strings.TrimSpace(value)
	if !strings.HasSuffix(value, "%") {
		return 0, errors.New("invalid percentage")
	}
	n, err := strconv.ParseFloat(strings.TrimSuffix(value, "%"), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 100 {
		return 0, errors.New("invalid percentage")
	}
	return n / 100, nil
}
