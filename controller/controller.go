package controller

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/zap/zapcore"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
	appsv1 "xiaoshiai.cn/installer/apis/apps/v1"
)

func GetScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(apiextensionsv1.AddToScheme(scheme))
	utilruntime.Must(appsv1.AddToScheme(scheme))
	return scheme
}

type Options struct {
	MetricsAddr string `json:"metricsAddr,omitempty" description:"The address the metric endpoint binds to."`
	ProbeAddr   string `json:"probeAddr,omitempty" description:"The address the probe endpoint binds to."`

	LeaderElection   bool   `json:"leaderElection,omitempty" description:"Enable leader election for controller manager."`
	LeaderElectionID string `json:"leaderElectionID,omitempty" description:"The ID to use for leader election."`

	CacheDir string `json:"cacheDir,omitempty" description:"The directory to cache downloaded bundle charts."`

	Concurrency           int           `json:"concurrency,omitempty" description:"The number of concurrent reconciles for each controller."`
	ReconciliationTimeout time.Duration `json:"reconciliationTimeout,omitempty" description:"The maximum duration of one reconciliation."`

	// AllowClusterScopedNamespaces is a list of namespaces whose instances are always allowed
	// to create cluster-scoped resources. Namespaces not in this list can still be allowed
	// via the "apps.xiaoshiai.cn/allow-cluster-scoped" annotation on the Namespace.
	AllowClusterScopedNamespaces []string `json:"allowClusterScopedNamespaces,omitempty" description:"Namespaces allowed to create cluster-scoped resources."`
}

func NewDefaultOptions() *Options {
	home, _ := os.UserHomeDir()
	return &Options{
		MetricsAddr:                  ":9090",
		ProbeAddr:                    ":8081",
		LeaderElection:               false,
		LeaderElectionID:             "installer-leader-election",
		CacheDir:                     filepath.Join(home, ".cache", "installer"),
		Concurrency:                  5,
		ReconciliationTimeout:        15 * time.Minute,
		AllowClusterScopedNamespaces: []string{"kube-system"},
	}
}

func Run(ctx context.Context, options *Options) error {
	log := zap.New(
		zap.UseDevMode(true),
		zap.StacktraceLevel(zapcore.FatalLevel),
	)

	ctrl.SetLogger(log)

	setupLog := ctrl.Log.WithName("setup")
	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 GetScheme(),
		HealthProbeBindAddress: options.ProbeAddr,
		Metrics:                server.Options{BindAddress: options.MetricsAddr},
		LeaderElection:         options.LeaderElection,
		LeaderElectionID:       options.LeaderElectionID,
	})
	if err != nil {
		setupLog.Error(err, "unable to create manager")
		return err
	}

	// setup healthz
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		return err
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		return err
	}

	// setup controllers
	if err := Setup(ctx, mgr, options); err != nil {
		setupLog.Error(err, "unable to set up helm controller")
		return err
	}

	// setup Instance metrics on the manager metrics endpoint
	if err := SetupInstanceMetrics(ctx, mgr); err != nil {
		setupLog.Error(err, "unable to set up Instance metrics")
		return err
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "problem running manager")
		return err
	}
	return nil
}
