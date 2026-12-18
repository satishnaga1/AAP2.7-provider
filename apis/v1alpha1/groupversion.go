// Package v1alpha1 contains the native.aap.m.crossplane.io API types.
// +kubebuilder:object:generate=true
// +groupName=native.aap.m.crossplane.io
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// SchemeGroupVersion is the API group and version of this package.
var SchemeGroupVersion = schema.GroupVersion{Group: "native.aap.m.crossplane.io", Version: "v1alpha1"}

// Kinds defined by this package.
var (
	JobRunKind                  = SchemeGroupVersion.WithKind("JobRun")
	ProviderConfigKind          = SchemeGroupVersion.WithKind("ProviderConfig")
	ClusterProviderConfigKind   = SchemeGroupVersion.WithKind("ClusterProviderConfig")
	ProviderConfigUsageKind     = SchemeGroupVersion.WithKind("ProviderConfigUsage")
	ProviderConfigUsageListKind = SchemeGroupVersion.WithKind("ProviderConfigUsageList")
)

// AddToScheme registers every type in this package.
func AddToScheme(s *runtime.Scheme) error {
	s.AddKnownTypes(SchemeGroupVersion,
		&JobRun{}, &JobRunList{},
		&ProviderConfig{}, &ProviderConfigList{},
		&ClusterProviderConfig{}, &ClusterProviderConfigList{},
		&ProviderConfigUsage{}, &ProviderConfigUsageList{},
	)
	metav1.AddToGroupVersion(s, SchemeGroupVersion)
	return nil
}
