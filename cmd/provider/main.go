// Command provider runs the AAP Crossplane provider.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	xpcontroller "github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/controller"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "provider-aap:", err)
		os.Exit(1)
	}
}

func run() error {
	debug := flag.Bool("debug", false, "Log every reconcile.")
	leader := flag.Bool("leader-election", false, "Use leader election.")
	poll := flag.Duration("poll", 5*time.Minute, "How often to check finished jobs.")
	workers := flag.Int("workers", 10, "Maximum concurrent reconciles per kind.")
	flag.Parse()

	zl := zap.New(zap.UseDevMode(*debug))
	ctrl.SetLogger(zl)

	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return err
	}
	if err := v1alpha1.AddToScheme(s); err != nil {
		return err
	}
	cfg, err := ctrl.GetConfig()
	if err != nil {
		return err
	}
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:           s,
		LeaderElection:   *leader,
		LeaderElectionID: "provider-aap.native.aap.m.crossplane.io",
		// Read Secrets on demand instead of caching every Secret in the cluster.
		Client: client.Options{Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}}}},
	})
	if err != nil {
		return err
	}
	flags := &feature.Flags{}
	flags.Enable(feature.EnableBetaManagementPolicies)
	o := xpcontroller.Options{
		Logger:                  logging.NewLogrLogger(zl.WithName("provider-aap")),
		MaxConcurrentReconciles: *workers,
		PollInterval:            *poll,
		Features:                flags,
	}
	if err := controller.SetupConfigs(mgr, o); err != nil {
		return err
	}
	if err := controller.SetupJobRun(mgr, o); err != nil {
		return err
	}
	return mgr.Start(ctrl.SetupSignalHandler())
}
