// Package controller holds the provider's controllers.
package controller

import (
	"context"
	"fmt"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
)

type trackFn func(context.Context, resource.ModernManaged) error

func usageTracker(mgr ctrl.Manager) trackFn {
	return resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}).Track
}

// connect returns an AAP client for the provider config of a managed resource.
func connect(ctx context.Context, kube client.Client, track trackFn, mg resource.ModernManaged) (*aap.Client, error) {
	if err := track(ctx, mg); err != nil {
		return nil, fmt.Errorf("cannot track provider config usage: %w", err)
	}
	ref := mg.GetProviderConfigReference()
	var sel xpv2.SecretKeySelector
	switch ref.Kind {
	case v1alpha1.ProviderConfigKind.Kind:
		pc := &v1alpha1.ProviderConfig{}
		if err := kube.Get(ctx, types.NamespacedName{Namespace: mg.GetNamespace(), Name: ref.Name}, pc); err != nil {
			return nil, fmt.Errorf("cannot get ProviderConfig: %w", err)
		}
		// Always the resource's own namespace, so tenants cannot reach others' secrets.
		sel = *pc.Spec.Credentials.SecretRef.ToSecretKeySelector(mg.GetNamespace())
	case v1alpha1.ClusterProviderConfigKind.Kind:
		pc := &v1alpha1.ClusterProviderConfig{}
		if err := kube.Get(ctx, types.NamespacedName{Name: ref.Name}, pc); err != nil {
			return nil, fmt.Errorf("cannot get ClusterProviderConfig: %w", err)
		}
		sel = pc.Spec.Credentials.SecretRef
	default:
		return nil, fmt.Errorf("providerConfigRef.kind %q is not supported", ref.Kind)
	}
	s := &corev1.Secret{}
	if err := kube.Get(ctx, types.NamespacedName{Namespace: sel.Namespace, Name: sel.Name}, s); err != nil {
		return nil, fmt.Errorf("cannot get credentials secret: %w", err)
	}
	raw, ok := s.Data[sel.Key]
	if !ok {
		return nil, fmt.Errorf("secret %s/%s has no key %q", sel.Namespace, sel.Name, sel.Key)
	}
	return aap.New(raw)
}
