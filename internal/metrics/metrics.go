package metrics

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/T4HD3R/watchpost/internal/store"
)

// Metrics owns an isolated Prometheus registry and Watchpost's custom delivery & queue metrics.
type Metrics struct {
	liveTransfers     atomic.Int64
	Registry          *prometheus.Registry
	activeTransfers   prometheus.Gauge
	rejectedTransfers prometheus.Counter

	deliveriesEnqueued  *prometheus.CounterVec
	deliveriesCompleted *prometheus.CounterVec
	deliveryDuration    *prometheus.HistogramVec
	deliveryAttempts    *prometheus.CounterVec
	ruleAutoPauses      prometheus.Counter
	statusNotifications *prometheus.CounterVec
}

// New constructs a dedicated Prometheus registry with Go runtime, process, live queue depth,
// and custom Watchpost delivery metrics. Using a per-app registry avoids global collisions in tests.
func New(st *store.Store) *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	m := &Metrics{
		Registry:          reg,
		activeTransfers:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "watchpost_transfers_active", Help: "Number of admitted raw HTTP transfers."}),
		rejectedTransfers: prometheus.NewCounter(prometheus.CounterOpts{Name: "watchpost_transfers_rejected_total", Help: "Transfers rejected because all slots are busy."}),
		deliveriesEnqueued: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "watchpost",
			Name:      "deliveries_enqueued_total",
			Help:      "Total deliveries enqueued by trigger kind, channel category, and driver.",
		}, []string{"trigger_kind", "channel_category", "channel_driver"}),
		deliveriesCompleted: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "watchpost",
			Name:      "deliveries_completed_total",
			Help:      "Total deliveries settled into succeeded, failed, retried, or canceled state.",
		}, []string{"status", "channel_category", "channel_driver", "dry_run"}),
		deliveryDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "watchpost",
			Name:      "delivery_duration_seconds",
			Help:      "End-to-end execution duration of delivery attempts in seconds.",
			Buckets:   []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
		}, []string{"channel_category", "channel_driver", "status"}),
		deliveryAttempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "watchpost",
			Name:      "delivery_attempts_total",
			Help:      "Total outbound delivery attempts by driver, status, and stable error code.",
		}, []string{"channel_driver", "status", "error_code"}),
		ruleAutoPauses: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "watchpost",
			Name:      "rule_auto_pauses_total",
			Help:      "Total number of times rule auto-pause has tripped due to consecutive failures.",
		}),
		statusNotifications: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "watchpost",
			Name:      "status_notifications_total",
			Help:      "Total bypass status notifications processed by event, driver, and result.",
		}, []string{"event", "channel_driver", "result"}),
	}

	reg.MustRegister(
		m.activeTransfers, m.rejectedTransfers, m.deliveriesEnqueued,
		m.deliveriesCompleted,
		m.deliveryDuration,
		m.deliveryAttempts,
		m.ruleAutoPauses,
		m.statusNotifications,
	)

	if st != nil {
		reg.MustRegister(&queueStatsCollector{
			store:    st,
			cacheTTL: 5 * time.Second,
			depthDesc: prometheus.NewDesc(
				"watchpost_queue_depth",
				"Current number of deliveries in the SQLite queue by state.",
				[]string{"state"},
				nil,
			),
			backlogDesc: prometheus.NewDesc(
				"watchpost_queue_backlog_seconds",
				"Age in seconds of the oldest due pending delivery.",
				nil,
				nil,
			),
		})
	}
	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

func (m *Metrics) RecordEnqueued(triggerKind, category, driver string) {
	if m == nil {
		return
	}
	m.deliveriesEnqueued.WithLabelValues(triggerKind, category, driver).Inc()
}

func (m *Metrics) RecordCompleted(status, category, driver string, dryRun bool, duration time.Duration) {
	if m == nil {
		return
	}
	m.deliveriesCompleted.WithLabelValues(status, category, driver, strconv.FormatBool(dryRun)).Inc()
	m.deliveryDuration.WithLabelValues(category, driver, status).Observe(duration.Seconds())
}

func (m *Metrics) RecordAttempt(driver, status, errorCode string) {
	if m == nil {
		return
	}
	if errorCode == "" {
		errorCode = "none"
	}
	m.deliveryAttempts.WithLabelValues(driver, status, errorCode).Inc()
}

func (m *Metrics) RecordAutoPause() {
	if m == nil {
		return
	}
	m.ruleAutoPauses.Inc()
}

func (m *Metrics) RecordStatusNotification(event, driver, result string) {
	if m == nil {
		return
	}
	m.statusNotifications.WithLabelValues(event, driver, result).Inc()
}

type queueStatsCollector struct {
	store       *store.Store
	depthDesc   *prometheus.Desc
	backlogDesc *prometheus.Desc
	cacheTTL    time.Duration

	mu       sync.Mutex
	cached   store.QueueStats
	cachedAt time.Time
	hasCache bool
}

func (c *queueStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.depthDesc
	ch <- c.backlogDesc
}

func (c *queueStatsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	var st store.QueueStats
	useCached := c.hasCache && time.Since(c.cachedAt) < c.cacheTTL
	if useCached {
		st = c.cached
	}
	c.mu.Unlock()

	if !useCached {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		fresh, err := c.store.QueueStats(ctx)
		if err != nil {
			return
		}
		c.mu.Lock()
		c.cached = fresh
		c.cachedAt = time.Now()
		c.hasCache = true
		c.mu.Unlock()
		st = fresh
	}

	ch <- prometheus.MustNewConstMetric(c.depthDesc, prometheus.GaugeValue, float64(st.Staged), "staged")
	ch <- prometheus.MustNewConstMetric(c.depthDesc, prometheus.GaugeValue, float64(st.Pending), "pending")
	ch <- prometheus.MustNewConstMetric(c.depthDesc, prometheus.GaugeValue, float64(st.Retrying), "retrying")
	ch <- prometheus.MustNewConstMetric(c.depthDesc, prometheus.GaugeValue, float64(st.Running), "running")
	ch <- prometheus.MustNewConstMetric(c.depthDesc, prometheus.GaugeValue, float64(st.Failed), "failed")
	ch <- prometheus.MustNewConstMetric(c.backlogDesc, prometheus.GaugeValue, st.BacklogSec)
}

func (m *Metrics) EnterTransfer() {
	if m != nil {
		m.activeTransfers.Inc()
		m.liveTransfers.Add(1)
	}
}
func (m *Metrics) LeaveTransfer() {
	if m != nil {
		m.activeTransfers.Dec()
		m.liveTransfers.Add(-1)
	}
}
func (m *Metrics) RejectTransfer() {
	if m != nil {
		m.rejectedTransfers.Inc()
	}
}

func (m *Metrics) ActiveTransfers() int64 {
	if m == nil {
		return 0
	}
	return m.liveTransfers.Load()
}
