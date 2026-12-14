package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Registry is a lightweight, zero-dependency Prometheus text-format metrics collector.
type Registry struct {
	mu       sync.RWMutex
	counters map[string]uint64
	gauges   map[string]float64
}

var Default = NewRegistry()

func NewRegistry() *Registry {
	return &Registry{
		counters: make(map[string]uint64),
		gauges:   make(map[string]float64),
	}
}

func (r *Registry) IncCounter(name string, labels map[string]string) {
	key := formatKey(name, labels)
	r.mu.Lock()
	r.counters[key]++
	r.mu.Unlock()
}

func (r *Registry) SetGauge(name string, labels map[string]string, val float64) {
	key := formatKey(name, labels)
	r.mu.Lock()
	r.gauges[key] = val
	r.mu.Unlock()
}

func (r *Registry) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		// Snapshot under RLock, then format/write to socket without holding any lock.
		r.mu.RLock()
		cSnap := make(map[string]uint64, len(r.counters))
		for k, v := range r.counters {
			cSnap[k] = v
		}
		gSnap := make(map[string]float64, len(r.gauges))
		for k, v := range r.gauges {
			gSnap[k] = v
		}
		r.mu.RUnlock()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

		var sb strings.Builder
		cKeys := make([]string, 0, len(cSnap))
		for k := range cSnap {
			cKeys = append(cKeys, k)
		}
		sort.Strings(cKeys)
		for _, k := range cKeys {
			fmt.Fprintf(&sb, "%s %d\n", k, cSnap[k])
		}

		gKeys := make([]string, 0, len(gSnap))
		for k := range gSnap {
			gKeys = append(gKeys, k)
		}
		sort.Strings(gKeys)
		for _, k := range gKeys {
			fmt.Fprintf(&sb, "%s %g\n", k, gSnap[k])
		}
		_, _ = w.Write([]byte(sb.String()))
	}
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func formatKey(name string, labels map[string]string) string {
	if len(labels) == 0 {
		return name
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, k, labelEscaper.Replace(labels[k])))
	}
	return fmt.Sprintf("%s{%s}", name, strings.Join(parts, ","))
}
