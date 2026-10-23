package controller

import (
	"maps"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	toolscache "k8s.io/client-go/tools/cache"
	appsv1 "xiaoshiai.cn/installer/apis/apps/v1"
)

func TestInstanceMetricsCollect(t *testing.T) {
	metrics, registry := newTestInstanceMetrics(t)

	instance := &appsv1.Instance{
		ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "demo"},
		Spec: appsv1.InstanceSpec{
			Kind:  appsv1.InstanceKindHelm,
			Chart: "demo",
		},
		Status: appsv1.InstanceStatus{
			Phase:      appsv1.PhaseHealthy,
			Replicas:   3,
			Version:    "1.2.3",
			AppVersion: "4.5.6",
			Conditions: []metav1.Condition{{
				Type:   appsv1.ConditionReady,
				Status: metav1.ConditionTrue,
			}},
		},
	}
	metrics.upsert(instance)

	assertInstanceMetricSamples(t, registry, map[string]float64{
		`installer_instance_status_phase{instance="demo",namespace="team-a",phase="Healthy"}`:                                      1,
		`installer_instance_status_ready{instance="demo",namespace="team-a"}`:                                                      1,
		`installer_instance_status_replicas{instance="demo",namespace="team-a"}`:                                                   3,
		`installer_instance_info{app_version="4.5.6",chart="demo",instance="demo",kind="helm",namespace="team-a",version="1.2.3"}`: 1,
	})
}

func TestInstanceMetricsWithoutReadyCondition(t *testing.T) {
	metrics, registry := newTestInstanceMetrics(t)

	metrics.upsert(&appsv1.Instance{
		ObjectMeta: metav1.ObjectMeta{Namespace: "team-b", Name: "pending"},
	})

	assertInstanceMetricSamples(t, registry, map[string]float64{
		`installer_instance_status_phase{instance="pending",namespace="team-b",phase="Unknown"}`:                           1,
		`installer_instance_status_replicas{instance="pending",namespace="team-b"}`:                                        0,
		`installer_instance_info{app_version="",chart="",instance="pending",kind="unknown",namespace="team-b",version=""}`: 1,
	})
}

func TestInstanceMetricsUpdateAndDelete(t *testing.T) {
	metrics, registry := newTestInstanceMetrics(t)

	instance := &appsv1.Instance{
		ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "demo"},
		Spec:       appsv1.InstanceSpec{Kind: appsv1.InstanceKindHelm},
		Status: appsv1.InstanceStatus{
			Phase:      appsv1.PhaseHealthy,
			Replicas:   2,
			Conditions: []metav1.Condition{{Type: appsv1.ConditionReady, Status: metav1.ConditionTrue}},
		},
	}
	metrics.upsert(instance)

	instance.Status.Phase = appsv1.PhaseFailed
	instance.Status.Replicas = 0
	instance.Status.Conditions[0].Status = metav1.ConditionFalse
	metrics.upsert(instance)

	samples := gatherInstanceMetricSamples(t, registry)
	if got := samples[`installer_instance_status_phase{instance="demo",namespace="team-a",phase="Failed"}`]; got != 1 {
		t.Fatalf("expected failed phase sample, got %v in %v", got, samples)
	}
	if got := samples[`installer_instance_status_ready{instance="demo",namespace="team-a"}`]; got != 0 {
		t.Fatalf("expected ready=0, got %v", got)
	}
	if _, ok := samples[`installer_instance_status_phase{instance="demo",namespace="team-a",phase="Healthy"}`]; ok {
		t.Fatalf("stale Healthy phase sample remains: %v", samples)
	}

	metrics.deleteFromEvent(toolscache.DeletedFinalStateUnknown{Obj: instance})
	if samples := gatherInstanceMetricSamples(t, registry); len(samples) != 0 {
		t.Fatalf("expected no samples after delete, got %v", samples)
	}
}

func newTestInstanceMetrics(t *testing.T) (*instanceMetrics, *prometheus.Registry) {
	t.Helper()
	metrics := newInstanceMetrics()
	registry := prometheus.NewRegistry()
	if err := registry.Register(metrics); err != nil {
		t.Fatalf("register metrics: %v", err)
	}
	return metrics, registry
}

func assertInstanceMetricSamples(t *testing.T, gatherer prometheus.Gatherer, expected map[string]float64) {
	t.Helper()
	actual := gatherInstanceMetricSamples(t, gatherer)
	if !maps.Equal(actual, expected) {
		t.Fatalf("unexpected metric samples:\nactual:   %v\nexpected: %v", actual, expected)
	}
}

func gatherInstanceMetricSamples(t *testing.T, gatherer prometheus.Gatherer) map[string]float64 {
	t.Helper()
	families, err := gatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	samples := make(map[string]float64)
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			labels := make([]string, 0, len(metric.GetLabel()))
			for _, label := range metric.GetLabel() {
				labels = append(labels, label.GetName()+"="+strconv.Quote(label.GetValue()))
			}
			sort.Strings(labels)
			name := family.GetName()
			if len(labels) > 0 {
				name += "{" + strings.Join(labels, ",") + "}"
			}
			samples[name] = metric.GetGauge().GetValue()
		}
	}
	return samples
}
