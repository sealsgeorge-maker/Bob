package autoscaler

import "github.com/prometheus/client_golang/prometheus"

// Metrics for the pause pod autoscaler.
type Metrics struct {
	desiredPods     *prometheus.GaugeVec
	currentPods     *prometheus.GaugeVec
	activeJobs      *prometheus.GaugeVec
	reconcileTotal  *prometheus.CounterVec
	reconcileErrors *prometheus.CounterVec
	scaleOperations *prometheus.CounterVec
}

// NewMetrics creates a new Metrics instance.
func NewMetrics() *Metrics {
	return &Metrics{
		desiredPods: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "gitlab_runner_autoscaler_pause_pods_desired",
				Help: "The desired number of pause pods based on current policy.",
			},
			[]string{"runner", "namespace"},
		),
		currentPods: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "gitlab_runner_autoscaler_pause_pods_current",
				Help: "The current number of pause pods.",
			},
			[]string{"runner", "namespace"},
		),
		activeJobs: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "gitlab_runner_autoscaler_active_jobs",
				Help: "The number of active jobs tracked by the autoscaler.",
			},
			[]string{"runner", "namespace"},
		),
		reconcileTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_autoscaler_reconcile_total",
				Help: "Total number of reconciliation runs.",
			},
			[]string{"runner", "namespace"},
		),
		reconcileErrors: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_autoscaler_reconcile_errors_total",
				Help: "Total number of reconciliation errors.",
			},
			[]string{"runner", "namespace"},
		),
		scaleOperations: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_autoscaler_scale_operations_total",
				Help: "Total number of scale operations performed.",
			},
			[]string{"runner", "namespace", "direction"}, // direction: up, down
		),
	}
}

// Describe implements prometheus.Collector.
func (m *Metrics) Describe(ch chan<- *prometheus.Desc) {
	m.desiredPods.Describe(ch)
	m.currentPods.Describe(ch)
	m.activeJobs.Describe(ch)
	m.reconcileTotal.Describe(ch)
	m.reconcileErrors.Describe(ch)
	m.scaleOperations.Describe(ch)
}

// Collect implements prometheus.Collector.
func (m *Metrics) Collect(ch chan<- prometheus.Metric) {
	m.desiredPods.Collect(ch)
	m.currentPods.Collect(ch)
	m.activeJobs.Collect(ch)
	m.reconcileTotal.Collect(ch)
	m.reconcileErrors.Collect(ch)
	m.scaleOperations.Collect(ch)
}

// SetDesiredPods sets the desired pods gauge.
func (m *Metrics) SetDesiredPods(runner, namespace string, count int32) {
	m.desiredPods.WithLabelValues(runner, namespace).Set(float64(count))
}

// SetCurrentPods sets the current pods gauge.
func (m *Metrics) SetCurrentPods(runner, namespace string, count int32) {
	m.currentPods.WithLabelValues(runner, namespace).Set(float64(count))
}

// SetActiveJobs sets the active jobs gauge.
func (m *Metrics) SetActiveJobs(runner, namespace string, count int) {
	m.activeJobs.WithLabelValues(runner, namespace).Set(float64(count))
}

// IncReconcileTotal increments the reconcile counter.
func (m *Metrics) IncReconcileTotal(runner, namespace string) {
	m.reconcileTotal.WithLabelValues(runner, namespace).Inc()
}

// IncReconcileErrors increments the reconcile errors counter.
func (m *Metrics) IncReconcileErrors(runner, namespace string) {
	m.reconcileErrors.WithLabelValues(runner, namespace).Inc()
}

// IncScaleUp increments the scale up counter.
func (m *Metrics) IncScaleUp(runner, namespace string) {
	m.scaleOperations.WithLabelValues(runner, namespace, "up").Inc()
}

// IncScaleDown increments the scale down counter.
func (m *Metrics) IncScaleDown(runner, namespace string) {
	m.scaleOperations.WithLabelValues(runner, namespace, "down").Inc()
}
