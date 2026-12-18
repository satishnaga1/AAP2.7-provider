// Package v1alpha1 contains the native.aap.m.crossplane.io API types.
// +kubebuilder:object:generate=true
// +groupName=native.aap.m.crossplane.io
package v1alpha1

//go:generate go run ../../hack/gen zz_generated.kinds.go
//go:generate go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0 object crd paths=. output:crd:dir=../../package/crds

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// SchemeGroupVersion is the API group and version of this package.
var SchemeGroupVersion = schema.GroupVersion{Group: "native.aap.m.crossplane.io", Version: "v1alpha1"}

// Provider config kinds. The managed kinds are generated.
var (
	ProviderConfigKind          = SchemeGroupVersion.WithKind("ProviderConfig")
	ClusterProviderConfigKind   = SchemeGroupVersion.WithKind("ClusterProviderConfig")
	ProviderConfigUsageKind     = SchemeGroupVersion.WithKind("ProviderConfigUsage")
	ProviderConfigUsageListKind = SchemeGroupVersion.WithKind("ProviderConfigUsageList")
)

// AddToScheme registers every type in this package.
func AddToScheme(s *runtime.Scheme) error {
	s.AddKnownTypes(SchemeGroupVersion, knownTypes()...)
	s.AddKnownTypes(SchemeGroupVersion,
		&ProviderConfig{}, &ProviderConfigList{},
		&ClusterProviderConfig{}, &ClusterProviderConfigList{},
		&ProviderConfigUsage{}, &ProviderConfigUsageList{},
	)
	metav1.AddToGroupVersion(s, SchemeGroupVersion)
	return nil
}
