package v1alpha1

import (
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// JobRunParameters describe one launch of an AAP job template.
//
// Only a change to triggers launches another job. Editing any other field
// after launch has no effect until triggers changes too.
// +kubebuilder:validation:XValidation:rule="has(self.jobTemplateId) != has(self.jobTemplateName)",message="set exactly one of jobTemplateId or jobTemplateName"
type JobRunParameters struct {
	// JobTemplateID is the numeric ID of the job template.
	// +optional
	// +kubebuilder:validation:Minimum=1
	JobTemplateID *int64 `json:"jobTemplateId,omitempty"`

	// JobTemplateName is the exact name of the job template.
	// +optional
	// +kubebuilder:validation:MinLength=1
	JobTemplateName *string `json:"jobTemplateName,omitempty"`

	// Organization narrows jobTemplateName when the name is not unique.
	// +optional
	Organization *string `json:"organization,omitempty"`

	// InventoryID overrides the inventory.
	// +optional
	InventoryID *int64 `json:"inventoryId,omitempty"`

	// CredentialIDs replace the credentials of the template.
	// +optional
	CredentialIDs []int64 `json:"credentialIds,omitempty"`

	// Limit restricts the run to matching hosts.
	// +optional
	Limit *string `json:"limit,omitempty"`

	// JobType is run, or check for a dry run.
	// +optional
	// +kubebuilder:validation:Enum=run;check
	JobType *string `json:"jobType,omitempty"`

	// JobTags is a comma separated list of tags to run.
	// +optional
	JobTags *string `json:"jobTags,omitempty"`

	// SkipTags is a comma separated list of tags to skip.
	// +optional
	SkipTags *string `json:"skipTags,omitempty"`

	// ExtraVars are passed to the playbook. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraVars *runtime.RawExtension `json:"extraVars,omitempty"`

	// Triggers are arbitrary values. Changing them launches a new job.
	// +optional
	Triggers map[string]string `json:"triggers,omitempty"`

	// CancelOnDelete cancels a job that is still running when this resource
	// is deleted. By default the job is left to finish. The AAP job record is
	// never deleted.
	// +optional
	CancelOnDelete bool `json:"cancelOnDelete,omitempty"`
}

// JobRunObservation is the observed state of the launched job.
type JobRunObservation struct {
	// ID of the job in AAP.
	ID int64 `json:"id,omitempty"`
	// Name of the job.
	Name string `json:"name,omitempty"`
	// Status reported by AAP, or "missing" if AAP no longer has the job.
	Status string `json:"status,omitempty"`
	// Explanation given by AAP for a failure, if any.
	Explanation string `json:"explanation,omitempty"`
	// Started is when the job started.
	Started string `json:"started,omitempty"`
	// Finished is when the job finished.
	Finished string `json:"finished,omitempty"`
}

// JobRunSpec is the desired state of a JobRun.
type JobRunSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              JobRunParameters `json:"forProvider"`
}

// JobRunStatus is the observed state of a JobRun.
type JobRunStatus struct {
	xpv2.ManagedResourceStatus `json:",inline"`
	AtProvider                 JobRunObservation `json:"atProvider,omitempty"`
}

// JobRun launches an AAP job template and reports the result. It becomes Ready
// when the job succeeds.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,aap}
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="JOB",type="integer",JSONPath=".status.atProvider.id"
// +kubebuilder:printcolumn:name="STATUS",type="string",JSONPath=".status.atProvider.status"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
type JobRun struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              JobRunSpec   `json:"spec"`
	Status            JobRunStatus `json:"status,omitempty"`
}

// JobRunList is a list of JobRuns.
// +kubebuilder:object:root=true
type JobRunList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []JobRun `json:"items"`
}

// SetConditions sets status conditions.
func (j *JobRun) SetConditions(c ...xpv2.Condition) { j.Status.SetConditions(c...) }

// GetCondition returns a status condition.
func (j *JobRun) GetCondition(t xpv2.ConditionType) xpv2.Condition { return j.Status.GetCondition(t) }

// SetManagementPolicies sets the management policies.
func (j *JobRun) SetManagementPolicies(p xpv2.ManagementPolicies) { j.Spec.ManagementPolicies = p }

// GetManagementPolicies returns the management policies.
func (j *JobRun) GetManagementPolicies() xpv2.ManagementPolicies { return j.Spec.ManagementPolicies }

// SetProviderConfigReference sets the provider config reference.
func (j *JobRun) SetProviderConfigReference(r *xpv2.ProviderConfigReference) {
	j.Spec.ProviderConfigReference = r
}

// GetProviderConfigReference returns the provider config reference.
func (j *JobRun) GetProviderConfigReference() *xpv2.ProviderConfigReference {
	return j.Spec.ProviderConfigReference
}

// SetWriteConnectionSecretToReference sets the connection secret reference.
func (j *JobRun) SetWriteConnectionSecretToReference(r *xpv2.LocalSecretReference) {
	j.Spec.WriteConnectionSecretToReference = r
}

// GetWriteConnectionSecretToReference returns the connection secret reference.
func (j *JobRun) GetWriteConnectionSecretToReference() *xpv2.LocalSecretReference {
	return j.Spec.WriteConnectionSecretToReference
}
