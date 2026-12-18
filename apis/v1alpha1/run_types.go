package v1alpha1

import "k8s.io/apimachinery/pkg/runtime"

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

// WorkflowRunParameters describe one launch of an AAP workflow job template.
//
// Only a change to triggers launches another workflow. Editing any other field
// after launch has no effect until triggers changes too.
// +kubebuilder:validation:XValidation:rule="has(self.workflowJobTemplateId) != has(self.workflowJobTemplateName)",message="set exactly one of workflowJobTemplateId or workflowJobTemplateName"
type WorkflowRunParameters struct {
	// WorkflowJobTemplateID is the numeric ID of the workflow job template.
	// +optional
	// +kubebuilder:validation:Minimum=1
	WorkflowJobTemplateID *int64 `json:"workflowJobTemplateId,omitempty"`

	// WorkflowJobTemplateName is the exact name of the workflow job template.
	// +optional
	// +kubebuilder:validation:MinLength=1
	WorkflowJobTemplateName *string `json:"workflowJobTemplateName,omitempty"`

	// Organization narrows workflowJobTemplateName when the name is not unique.
	// +optional
	Organization *string `json:"organization,omitempty"`

	// InventoryID overrides the inventory.
	// +optional
	InventoryID *int64 `json:"inventoryId,omitempty"`

	// Limit restricts the run to matching hosts.
	// +optional
	Limit *string `json:"limit,omitempty"`

	// JobTags is a comma separated list of tags to run.
	// +optional
	JobTags *string `json:"jobTags,omitempty"`

	// SkipTags is a comma separated list of tags to skip.
	// +optional
	SkipTags *string `json:"skipTags,omitempty"`

	// ExtraVars are passed to the workflow. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraVars *runtime.RawExtension `json:"extraVars,omitempty"`

	// Triggers are arbitrary values. Changing them launches a new workflow.
	// +optional
	Triggers map[string]string `json:"triggers,omitempty"`

	// CancelOnDelete cancels a workflow that is still running when this
	// resource is deleted. By default it is left to finish. The AAP job record
	// is never deleted.
	// +optional
	CancelOnDelete bool `json:"cancelOnDelete,omitempty"`
}

// RunObservation is the observed state of a launched job or workflow.
type RunObservation struct {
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
