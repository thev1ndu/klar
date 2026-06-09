package runtime

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics holds all Prometheus counters and histograms for the proxy.
type Metrics struct {
	RequestsTotal       prometheus.Counter
	FailuresTotal       prometheus.Counter
	CorrectionsTotal    prometheus.Counter
	ThrottleRejections  prometheus.Counter
	RetryLatency        prometheus.Histogram
}

func NewMetrics() *Metrics {
	return &Metrics{
		RequestsTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "mcpgw_requests_total",
			Help: "Total number of proxied requests.",
		}),
		FailuresTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "mcpgw_failures_total",
			Help: "Total number of requests that returned >= 400.",
		}),
		CorrectionsTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "mcpgw_corrections_total",
			Help: "Successful self-healing corrections.",
		}),
		ThrottleRejections: promauto.NewCounter(prometheus.CounterOpts{
			Name: "mcpgw_throttle_rejections_total",
			Help: "Requests rejected by the adaptive token bucket.",
		}),
		RetryLatency: promauto.NewHistogram(prometheus.HistogramOpts{
			Name:    "mcpgw_retry_latency_seconds",
			Help:    "Latency overhead added by the self-healing retry loop.",
			Buckets: prometheus.DefBuckets,
		}),
	}
}
