package v1alpha1

import (
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"k8s.io/apimachinery/pkg/runtime"
)

// The JSON name of every field below is the AAP API field name in camel case.
// The controller relies on that; see internal/controller/kinds.go for the
// exceptions. Unset fields are left as they are in AAP.

// ObjectObservation is the observed state of an AAP object.
type ObjectObservation struct {
	// ID of the object in AAP.
	ID int64 `json:"id,omitempty"`
	// Status of the last update, for objects that sync.
	Status string `json:"status,omitempty"`
	// SecretVersion is the version of the Secret last sent to AAP.
	SecretVersion string `json:"secretVersion,omitempty"`
}

// OrganizationParameters are the desired state of an organization.
type OrganizationParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
}

// ProjectParameters are the desired state of a project.
type ProjectParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization is the name of the organization.
	Organization string `json:"organization"`
	// +kubebuilder:validation:Enum=git;svn;insights;archive
	// +kubebuilder:default=git
	ScmType string `json:"scmType,omitempty"`
	// ScmURL is the repository address. Do not put a password in it.
	ScmURL string `json:"scmUrl"`
	// ScmBranch is a branch, tag or commit.
	// +optional
	ScmBranch *string `json:"scmBranch,omitempty"`
	// +optional
	ScmClean *bool `json:"scmClean,omitempty"`
	// +optional
	ScmDeleteOnUpdate *bool `json:"scmDeleteOnUpdate,omitempty"`
	// ScmUpdateOnLaunch syncs the project before each job.
	// +optional
	ScmUpdateOnLaunch *bool `json:"scmUpdateOnLaunch,omitempty"`
	// AllowOverride lets job templates choose another branch.
	// +optional
	AllowOverride *bool `json:"allowOverride,omitempty"`
	// Credential is the name of a source control credential.
	// +optional
	Credential *string `json:"credential,omitempty"`
	// DefaultEnvironment is the name of an execution environment.
	// +optional
	DefaultEnvironment *string `json:"defaultEnvironment,omitempty"`
}

// InventoryParameters are the desired state of an inventory.
type InventoryParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization is the name of the organization.
	Organization string `json:"organization"`
	// Variables apply to every host. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	Variables *runtime.RawExtension `json:"variables,omitempty"`
}

// InventorySourceParameters are the desired state of an inventory source.
type InventorySourceParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization narrows the names below. It is not sent to AAP.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// Inventory is the name of the inventory to fill.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="inventory cannot be changed"
	Inventory string `json:"inventory"`
	// Source is the AAP source type, for example scm, ec2, azure_rm or vmware.
	Source string `json:"source"`
	// SourceProject is the name of the project, when source is scm.
	// +optional
	SourceProject *string `json:"sourceProject,omitempty"`
	// SourcePath is the inventory file in the project.
	// +optional
	SourcePath *string `json:"sourcePath,omitempty"`
	// SourceVars configure the inventory plugin. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	SourceVars *runtime.RawExtension `json:"sourceVars,omitempty"`
	// Credential is the name of a credential.
	// +optional
	Credential *string `json:"credential,omitempty"`
	// Overwrite removes hosts and groups the source no longer has.
	// +optional
	Overwrite *bool `json:"overwrite,omitempty"`
	// +optional
	OverwriteVars *bool `json:"overwriteVars,omitempty"`
	// UpdateOnLaunch syncs the source before each job. This provider does not
	// sync a source by itself.
	// +optional
	UpdateOnLaunch *bool `json:"updateOnLaunch,omitempty"`
}

// HostParameters are the desired state of a host.
type HostParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization narrows the inventory name. It is not sent to AAP.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// Inventory is the name of the inventory.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="inventory cannot be changed"
	Inventory string `json:"inventory"`
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// Variables of the host. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	Variables *runtime.RawExtension `json:"variables,omitempty"`
}

// GroupParameters are the desired state of a group.
type GroupParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization narrows the inventory name. It is not sent to AAP.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// Inventory is the name of the inventory.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="inventory cannot be changed"
	Inventory string `json:"inventory"`
	// Variables of the group. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	Variables *runtime.RawExtension `json:"variables,omitempty"`
	// Hosts are the names of all hosts in the group. Others are removed from
	// the group. Leave unset to manage the hosts elsewhere.
	// +optional
	Hosts []string `json:"hosts,omitzero"`
	// Children are the names of all child groups. Others are removed from the
	// group. Leave unset to manage them elsewhere.
	// +optional
	Children []string `json:"children,omitzero"`
}

// CredentialParameters are the desired state of a credential.
type CredentialParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization is the name of the organization.
	Organization string `json:"organization"`
	// CredentialType is the name of the type, for example Machine, Source
	// Control or Amazon Web Services.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="credentialType cannot be changed"
	CredentialType string `json:"credentialType"`
	// Inputs that are not secret, for example username.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	Inputs *runtime.RawExtension `json:"inputs,omitempty"`
	// InputsSecretRef names a Secret in this namespace. Each key is an input of
	// the credential type, for example password or ssh_key_data.
	// +optional
	InputsSecretRef *xpv2.LocalSecretReference `json:"inputsSecretRef,omitempty"`
}

// ExecutionEnvironmentParameters are the desired state of an execution environment.
type ExecutionEnvironmentParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Image is the full image location, including the registry and tag.
	Image string `json:"image"`
	// Organization is the name of the organization. Unset means all of them.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// Credential is the name of a container registry credential.
	// +optional
	Credential *string `json:"credential,omitempty"`
	// +optional
	// +kubebuilder:validation:Enum=always;missing;never
	Pull *string `json:"pull,omitempty"`
}

// JobTemplateParameters are the desired state of a job template.
type JobTemplateParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization narrows the names below. It is not sent to AAP, which takes
	// the organization from the project.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// Project is the name of the project.
	Project string `json:"project"`
	// Playbook is the path of the playbook in the project.
	Playbook string `json:"playbook"`
	// Inventory is the name of the inventory. Required unless
	// askInventoryOnLaunch is true.
	// +optional
	Inventory *string `json:"inventory,omitempty"`
	// +optional
	// +kubebuilder:validation:Enum=run;check
	JobType *string `json:"jobType,omitempty"`
	// ExecutionEnvironment is the name of an execution environment.
	// +optional
	ExecutionEnvironment *string `json:"executionEnvironment,omitempty"`
	// Credentials are the names of all credentials. Others are removed. Leave
	// unset to manage them elsewhere.
	// +optional
	Credentials []string `json:"credentials,omitzero"`
	// +optional
	ScmBranch *string `json:"scmBranch,omitempty"`
	// +optional
	Forks *int64 `json:"forks,omitempty"`
	// +optional
	Limit *string `json:"limit,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=5
	Verbosity *int64 `json:"verbosity,omitempty"`
	// Timeout in seconds. 0 means none.
	// +optional
	Timeout *int64 `json:"timeout,omitempty"`
	// ExtraVars are passed to the playbook. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraVars *runtime.RawExtension `json:"extraVars,omitempty"`
	// +optional
	JobTags *string `json:"jobTags,omitempty"`
	// +optional
	SkipTags *string `json:"skipTags,omitempty"`
	// +optional
	BecomeEnabled *bool `json:"becomeEnabled,omitempty"`
	// +optional
	DiffMode *bool `json:"diffMode,omitempty"`
	// +optional
	UseFactCache *bool `json:"useFactCache,omitempty"`
	// +optional
	AllowSimultaneous *bool `json:"allowSimultaneous,omitempty"`

	// The ask fields are "Prompt on launch" in AAP. A JobRun may only override
	// what is enabled here.

	// +optional
	AskVariablesOnLaunch *bool `json:"askVariablesOnLaunch,omitempty"`
	// +optional
	AskLimitOnLaunch *bool `json:"askLimitOnLaunch,omitempty"`
	// +optional
	AskInventoryOnLaunch *bool `json:"askInventoryOnLaunch,omitempty"`
	// +optional
	AskCredentialOnLaunch *bool `json:"askCredentialOnLaunch,omitempty"`
	// +optional
	AskJobTypeOnLaunch *bool `json:"askJobTypeOnLaunch,omitempty"`
	// +optional
	AskTagsOnLaunch *bool `json:"askTagsOnLaunch,omitempty"`
	// +optional
	AskSkipTagsOnLaunch *bool `json:"askSkipTagsOnLaunch,omitempty"`
}

// WorkflowNode is one step of a workflow.
type WorkflowNode struct {
	// Identifier is the unique name of the step in this workflow.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Identifier string `json:"identifier"`

	// Set exactly one of the next four to the name of what the step runs.

	// +optional
	JobTemplate *string `json:"jobTemplate,omitempty"`
	// +optional
	WorkflowJobTemplate *string `json:"workflowJobTemplate,omitempty"`
	// Project is synced by this step.
	// +optional
	Project *string `json:"project,omitempty"`
	// InventorySource is synced by this step.
	// +optional
	InventorySource *string `json:"inventorySource,omitempty"`

	// Inventory is the name of an inventory that overrides the template's.
	// +optional
	Inventory *string `json:"inventory,omitempty"`
	// +optional
	Limit *string `json:"limit,omitempty"`
	// ExtraData are variables for this step. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraData *runtime.RawExtension `json:"extraData,omitempty"`
	// AllParentsMustConverge waits for every parent instead of any.
	// +optional
	AllParentsMustConverge *bool `json:"allParentsMustConverge,omitempty"`

	// SuccessNodes are the steps to run when this one succeeds.
	// +optional
	SuccessNodes []string `json:"successNodes,omitempty"`
	// FailureNodes are the steps to run when this one fails.
	// +optional
	FailureNodes []string `json:"failureNodes,omitempty"`
	// AlwaysNodes are the steps to run in any case.
	// +optional
	AlwaysNodes []string `json:"alwaysNodes,omitempty"`
}

// WorkflowJobTemplateParameters are the desired state of a workflow job template.
type WorkflowJobTemplateParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization is the name of the organization.
	Organization string `json:"organization"`
	// Inventory is the name of the inventory for steps that prompt for one.
	// +optional
	Inventory *string `json:"inventory,omitempty"`
	// +optional
	Limit *string `json:"limit,omitempty"`
	// +optional
	ScmBranch *string `json:"scmBranch,omitempty"`
	// ExtraVars are passed to every step. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraVars *runtime.RawExtension `json:"extraVars,omitempty"`
	// +optional
	AllowSimultaneous *bool `json:"allowSimultaneous,omitempty"`
	// +optional
	AskVariablesOnLaunch *bool `json:"askVariablesOnLaunch,omitempty"`
	// +optional
	AskLimitOnLaunch *bool `json:"askLimitOnLaunch,omitempty"`
	// +optional
	AskInventoryOnLaunch *bool `json:"askInventoryOnLaunch,omitempty"`
	// Nodes are all the steps. Steps that are not listed are deleted, including
	// those added in the AAP web interface. Leave unset to manage the steps in
	// AAP.
	// +optional
	Nodes []WorkflowNode `json:"nodes,omitzero"`
}

// ScheduleParameters are the desired state of a schedule.
// +kubebuilder:validation:XValidation:rule="[has(self.jobTemplate), has(self.workflowJobTemplate), has(self.project), has(self.inventorySource)].filter(x, x).size() == 1",message="set exactly one of jobTemplate, workflowJobTemplate, project or inventorySource"
type ScheduleParameters struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +optional
	Description *string `json:"description,omitempty"`
	// Organization narrows the names below. It is not sent to AAP.
	// +optional
	Organization *string `json:"organization,omitempty"`
	// +optional
	JobTemplate *string `json:"jobTemplate,omitempty"`
	// +optional
	WorkflowJobTemplate *string `json:"workflowJobTemplate,omitempty"`
	// +optional
	Project *string `json:"project,omitempty"`
	// +optional
	InventorySource *string `json:"inventorySource,omitempty"`
	// Rrule is the iCal rule, for example
	// "DTSTART;TZID=UTC:20270101T020000 RRULE:FREQ=DAILY;INTERVAL=1".
	Rrule string `json:"rrule"`
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// Inventory is the name of an inventory that overrides the template's.
	// +optional
	Inventory *string `json:"inventory,omitempty"`
	// +optional
	Limit *string `json:"limit,omitempty"`
	// ExtraData are variables for the run. Do not put secrets here.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	ExtraData *runtime.RawExtension `json:"extraData,omitempty"`
}
