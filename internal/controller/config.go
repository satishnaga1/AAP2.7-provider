package controller

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	xpcontroller "github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/providerconfig"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
)

// SetupConfigs adds the ProviderConfig controllers to the manager.
func SetupConfigs(mgr ctrl.Manager, o xpcontroller.Options) error {
	if err := setupConfig(mgr, o, v1alpha1.ProviderConfigKind, &v1alpha1.ProviderConfig{}); err != nil {
		return err
	}
	return setupConfig(mgr, o, v1alpha1.ClusterProviderConfigKind, &v1alpha1.ClusterProviderConfig{})
}

func setupConfig(mgr ctrl.Manager, o xpcontroller.Options, gvk schema.GroupVersionKind, obj client.Object) error {
	name := providerconfig.ControllerName(gvk.GroupKind().String())
	r := providerconfig.NewReconciler(mgr, resource.ProviderConfigKinds{
		Config:    gvk,
		Usage:     v1alpha1.ProviderConfigUsageKind,
		UsageList: v1alpha1.ProviderConfigUsageListKind,
	},
		providerconfig.WithLogger(o.Logger.WithValues("controller", name)),
		providerconfig.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // Required by crossplane-runtime.
	)
	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		For(obj).
		Watches(&v1alpha1.ProviderConfigUsage{}, &resource.EnqueueRequestForProviderConfig{Kind: gvk.Kind}).
		Complete(r)
}
