package v1alpha1

import (
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
)

// LocalCredentials selects a Secret in the namespace of the ProviderConfig.
type LocalCredentials struct {
	// +kubebuilder:validation:Enum=Secret
	// +kubebuilder:default=Secret
	Source xpv2.CredentialsSource `json:"source,omitempty"`
	// SecretRef selects a key holding the JSON credentials.
	SecretRef xpv2.LocalSecretKeySelector `json:"secretRef"`
}

// ClusterCredentials selects a Secret in any namespace.
type ClusterCredentials struct {
	// +kubebuilder:validation:Enum=Secret
	// +kubebuilder:default=Secret
	Source xpv2.CredentialsSource `json:"source,omitempty"`
	// SecretRef selects a key holding the JSON credentials.
	SecretRef xpv2.SecretKeySelector `json:"secretRef"`
}

// ProviderConfigSpec configures access to AAP.
type ProviderConfigSpec struct {
	Credentials LocalCredentials `json:"credentials"`
}

// ClusterProviderConfigSpec configures access to AAP.
type ClusterProviderConfigSpec struct {
	Credentials ClusterCredentials `json:"credentials"`
}

// ProviderConfig configures AAP access for JobRuns in its own namespace.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,providerconfig,aap}
type ProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ProviderConfigSpec        `json:"spec"`
	Status            xpv2.ProviderConfigStatus `json:"status,omitempty"`
}

// ProviderConfigList is a list of ProviderConfigs.
// +kubebuilder:object:root=true
type ProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfig `json:"items"`
}

// ClusterProviderConfig configures AAP access for JobRuns in every namespace.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,categories={crossplane,providerconfig,aap}
type ClusterProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ClusterProviderConfigSpec `json:"spec"`
	Status            xpv2.ProviderConfigStatus `json:"status,omitempty"`
}

// ClusterProviderConfigList is a list of ClusterProviderConfigs.
// +kubebuilder:object:root=true
type ClusterProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ClusterProviderConfig `json:"items"`
}

// ProviderConfigUsage records that a resource uses a provider config.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,providerconfig,aap}
type ProviderConfigUsage struct {
	metav1.TypeMeta               `json:",inline"`
	metav1.ObjectMeta             `json:"metadata,omitempty"`
	xpv2.TypedProviderConfigUsage `json:",inline"`
}

// ProviderConfigUsageList is a list of ProviderConfigUsages.
// +kubebuilder:object:root=true
type ProviderConfigUsageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfigUsage `json:"items"`
}

// SetConditions sets status conditions.
func (p *ProviderConfig) SetConditions(c ...xpv2.Condition) { p.Status.SetConditions(c...) }

// GetCondition returns a status condition.
func (p *ProviderConfig) GetCondition(t xpv2.ConditionType) xpv2.Condition {
	return p.Status.GetCondition(t)
}

// SetUsers sets the user count.
func (p *ProviderConfig) SetUsers(i int64) { p.Status.Users = i }

// GetUsers returns the user count.
func (p *ProviderConfig) GetUsers() int64 { return p.Status.Users }

// SetConditions sets status conditions.
func (p *ClusterProviderConfig) SetConditions(c ...xpv2.Condition) { p.Status.SetConditions(c...) }

// GetCondition returns a status condition.
func (p *ClusterProviderConfig) GetCondition(t xpv2.ConditionType) xpv2.Condition {
	return p.Status.GetCondition(t)
}

// SetUsers sets the user count.
func (p *ClusterProviderConfig) SetUsers(i int64) { p.Status.Users = i }

// GetUsers returns the user count.
func (p *ClusterProviderConfig) GetUsers() int64 { return p.Status.Users }

// SetProviderConfigReference sets the provider config reference.
func (u *ProviderConfigUsage) SetProviderConfigReference(r xpv2.ProviderConfigReference) {
	u.ProviderConfigReference = r
}

// GetProviderConfigReference returns the provider config reference.
func (u *ProviderConfigUsage) GetProviderConfigReference() xpv2.ProviderConfigReference {
	return u.ProviderConfigReference
}

// SetResourceReference sets the resource reference.
func (u *ProviderConfigUsage) SetResourceReference(r xpv2.TypedReference) { u.ResourceReference = r }

// GetResourceReference returns the resource reference.
func (u *ProviderConfigUsage) GetResourceReference() xpv2.TypedReference { return u.ResourceReference }

// GetItems returns the usages in this list.
func (l *ProviderConfigUsageList) GetItems() []resource.ProviderConfigUsage {
	out := make([]resource.ProviderConfigUsage, len(l.Items))
	for i := range l.Items {
		out[i] = &l.Items[i]
	}
	return out
}
