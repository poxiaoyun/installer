package controller

import (
	"context"
	"fmt"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	toolscache "k8s.io/client-go/tools/cache"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlcache "sigs.k8s.io/controller-runtime/pkg/cache"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
	appsv1 "xiaoshiai.cn/installer/apis/apps/v1"
)

var (
	instanceStatusPhaseDesc = prometheus.NewDesc(
		"installer_instance_status_phase",
		"Current phase of an Instance, with value 1 for the observed phase.",
		[]string{"namespace", "instance", "phase"},
		nil,
	)
	instanceStatusReadyDesc = prometheus.NewDesc(
		"installer_instance_status_ready",
		"Whether the Instance Ready condition is true (1) or not (0).",
		[]string{"namespace", "instance"},
		nil,
	)
	instanceStatusReplicasDesc = prometheus.NewDesc(
		"installer_instance_status_replicas",
		"Number of non-terminal Pods observed for the Instance.",
		[]string{"namespace", "instance"},
		nil,
	)
	instanceInfoDesc = prometheus.NewDesc(
		"installer_instance_info",
		"Metadata about an Instance, with value 1.",
		[]string{"namespace", "instance", "kind", "chart", "version", "app_version"},
		nil,
	)
)

const (
	instancePhaseUnknown = "Unknown"
	instanceKindUnknown  = "unknown"
)

type instanceMetricEntry struct {
	namespace  string
	name       string
	phase      string
	ready      bool
	readySet   bool
	replicas   int32
	kind       string
	chart      string
	version    string
	appVersion string
}

// instanceMetrics keeps an informer-backed snapshot of Instances so that
// collecting metrics never calls the API server or blocks on cache sync.
type instanceMetrics struct {
	mu      sync.RWMutex
	entries map[types.NamespacedName]instanceMetricEntry
}

func newInstanceMetrics() *instanceMetrics {
	return &instanceMetrics{entries: map[types.NamespacedName]instanceMetricEntry{}}
}

// SetupInstanceMetrics registers the Instance metrics collector. It reuses the
// manager cache informer created for the Instance controller, so it does not add
// an extra watch.
func SetupInstanceMetrics(ctx context.Context, mgr ctrl.Manager) error {
	informer, err := mgr.GetCache().GetInformer(ctx, &appsv1.Instance{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		return fmt.Errorf("get Instance informer for metrics: %w", err)
	}

	collector := newInstanceMetrics()
	if _, err := informer.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			collector.upsertFromEvent(obj)
		},
		UpdateFunc: func(_, obj any) {
			collector.upsertFromEvent(obj)
		},
		DeleteFunc: func(obj any) {
			collector.deleteFromEvent(obj)
		},
	}); err != nil {
		return fmt.Errorf("add Instance metrics event handler: %w", err)
	}
	if err := ctrlmetrics.Registry.Register(collector); err != nil {
		return fmt.Errorf("register Instance metrics: %w", err)
	}
	return nil
}

func (m *instanceMetrics) Describe(ch chan<- *prometheus.Desc) {
	ch <- instanceStatusPhaseDesc
	ch <- instanceStatusReadyDesc
	ch <- instanceStatusReplicasDesc
	ch <- instanceInfoDesc
}

func (m *instanceMetrics) Collect(ch chan<- prometheus.Metric) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, entry := range m.entries {
		ch <- prometheus.MustNewConstMetric(
			instanceStatusPhaseDesc,
			prometheus.GaugeValue,
			1,
			entry.namespace,
			entry.name,
			entry.phase,
		)
		if entry.readySet {
			ready := 0.0
			if entry.ready {
				ready = 1
			}
			ch <- prometheus.MustNewConstMetric(
				instanceStatusReadyDesc,
				prometheus.GaugeValue,
				ready,
				entry.namespace,
				entry.name,
			)
		}
		ch <- prometheus.MustNewConstMetric(
			instanceStatusReplicasDesc,
			prometheus.GaugeValue,
			float64(entry.replicas),
			entry.namespace,
			entry.name,
		)
		ch <- prometheus.MustNewConstMetric(
			instanceInfoDesc,
			prometheus.GaugeValue,
			1,
			entry.namespace,
			entry.name,
			entry.kind,
			entry.chart,
			entry.version,
			entry.appVersion,
		)
	}
}

func (m *instanceMetrics) upsertFromEvent(obj any) {
	instance, ok := instanceFromEventObject(obj)
	if !ok {
		return
	}
	m.upsert(instance)
}

func (m *instanceMetrics) deleteFromEvent(obj any) {
	instance, ok := instanceFromEventObject(obj)
	if !ok {
		return
	}
	m.mu.Lock()
	delete(m.entries, types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name})
	m.mu.Unlock()
}

func (m *instanceMetrics) upsert(instance *appsv1.Instance) {
	entry := instanceMetricEntry{
		namespace:  instance.Namespace,
		name:       instance.Name,
		phase:      string(instance.Status.Phase),
		replicas:   instance.Status.Replicas,
		kind:       string(instance.Spec.Kind),
		chart:      instance.Spec.Chart,
		version:    instance.Status.Version,
		appVersion: instance.Status.AppVersion,
	}
	if entry.phase == "" {
		entry.phase = instancePhaseUnknown
	}
	if entry.kind == "" {
		entry.kind = instanceKindUnknown
	}
	if condition := meta.FindStatusCondition(instance.Status.Conditions, appsv1.ConditionReady); condition != nil {
		entry.readySet = true
		entry.ready = condition.Status == metav1.ConditionTrue
	}

	m.mu.Lock()
	m.entries[types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name}] = entry
	m.mu.Unlock()
}

func instanceFromEventObject(obj any) (*appsv1.Instance, bool) {
	switch value := obj.(type) {
	case *appsv1.Instance:
		return value, true
	case toolscache.DeletedFinalStateUnknown:
		return instanceFromEventObject(value.Obj)
	case *toolscache.DeletedFinalStateUnknown:
		return instanceFromEventObject(value.Obj)
	default:
		return nil, false
	}
}
