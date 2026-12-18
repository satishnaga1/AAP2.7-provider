package controller

import (
	"errors"

	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"

	xpcontroller "github.com/crossplane/crossplane-runtime/v2/pkg/controller"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
)

// kind describes how a managed resource maps to the AAP API. Field names are
// AAP field names; see toBody.
type kind struct {
	gateway    bool              // Served by the platform gateway, not the controller.
	collection string            // API collection, e.g. job_templates.
	refs       map[string]string // Fields holding a name, to the collection it is in.
	scopeOnly  bool              // organization only narrows name lookups.
	unified    bool              // Runs one of the unifiedRefs.
	links      map[string]string // List fields kept in a sub-collection, to the collection of their names.
	syncs      bool              // Ready only when its status is successful.
}

// unifiedRefs are the fields that choose what a schedule or workflow step runs.
var unifiedRefs = map[string]string{
	"job_template":          "job_templates",
	"workflow_job_template": "workflow_job_templates",
	"project":               "projects",
	"inventory_source":      "inventory_sources",
}

// orgScoped are the collections that can be filtered by organization.
var orgScoped = map[string]bool{
	"projects": true, "inventories": true, "credentials": true, "execution_environments": true,
	"job_templates": true, "workflow_job_templates": true, "inventory_sources": true,
}

// jsonText are the fields AAP stores as JSON or YAML text.
var jsonText = map[string]bool{"variables": true, "extra_vars": true, "source_vars": true}

var (
	organizationKind = kind{gateway: true, collection: "organizations"}
	projectKind      = kind{collection: "projects", syncs: true, refs: map[string]string{
		"organization": "organizations", "credential": "credentials", "default_environment": "execution_environments",
	}}
	inventoryKind       = kind{collection: "inventories", refs: map[string]string{"organization": "organizations"}}
	inventorySourceKind = kind{collection: "inventory_sources", scopeOnly: true, refs: map[string]string{
		"inventory": "inventories", "source_project": "projects", "credential": "credentials",
	}}
	hostKind  = kind{collection: "hosts", scopeOnly: true, refs: map[string]string{"inventory": "inventories"}}
	groupKind = kind{
		collection: "groups", scopeOnly: true, refs: map[string]string{"inventory": "inventories"},
		links: map[string]string{"hosts": "hosts", "children": "groups"},
	}
	credentialKind = kind{collection: "credentials", refs: map[string]string{
		"organization": "organizations", "credential_type": "credential_types",
	}}
	executionEnvironmentKind = kind{collection: "execution_environments", refs: map[string]string{
		"organization": "organizations", "credential": "credentials",
	}}
	jobTemplateKind = kind{
		collection: "job_templates", scopeOnly: true,
		refs: map[string]string{
			"project": "projects", "inventory": "inventories", "execution_environment": "execution_environments",
		},
		links: map[string]string{"credentials": "credentials"},
	}
	workflowJobTemplateKind = kind{collection: "workflow_job_templates", refs: map[string]string{
		"organization": "organizations", "inventory": "inventories",
	}}
	scheduleKind = kind{collection: "schedules", scopeOnly: true, unified: true, refs: map[string]string{"inventory": "inventories"}}
)

// Setup adds every controller to the manager.
func Setup(mgr ctrl.Manager, o xpcontroller.Options) error {
	return errors.Join(
		setupConfig(mgr, o, v1alpha1.ProviderConfigKind, &v1alpha1.ProviderConfig{}),
		setupConfig(mgr, o, v1alpha1.ClusterProviderConfigKind, &v1alpha1.ClusterProviderConfig{}),

		setupRun(mgr, o, v1alpha1.JobRunKind, &v1alpha1.JobRun{}),
		setupRun(mgr, o, v1alpha1.WorkflowRunKind, &v1alpha1.WorkflowRun{}),

		setupObject(mgr, o, v1alpha1.OrganizationKind, organizationKind, &v1alpha1.Organization{}),
		setupObject(mgr, o, v1alpha1.ProjectKind, projectKind, &v1alpha1.Project{}),
		setupObject(mgr, o, v1alpha1.InventoryKind, inventoryKind, &v1alpha1.Inventory{}),
		setupObject(mgr, o, v1alpha1.InventorySourceKind, inventorySourceKind, &v1alpha1.InventorySource{}),
		setupObject(mgr, o, v1alpha1.HostKind, hostKind, &v1alpha1.Host{}),
		setupObject(mgr, o, v1alpha1.GroupKind, groupKind, &v1alpha1.Group{}),
		setupObject(mgr, o, v1alpha1.CredentialKind, credentialKind, &v1alpha1.Credential{}),
		setupObject(mgr, o, v1alpha1.ExecutionEnvironmentKind, executionEnvironmentKind, &v1alpha1.ExecutionEnvironment{}),
		setupObject(mgr, o, v1alpha1.JobTemplateKind, jobTemplateKind, &v1alpha1.JobTemplate{}),
		setupObject(mgr, o, v1alpha1.WorkflowJobTemplateKind, workflowJobTemplateKind, &v1alpha1.WorkflowJobTemplate{}),
		setupObject(mgr, o, v1alpha1.ScheduleKind, scheduleKind, &v1alpha1.Schedule{}),
	)
}

func controllerName(gvk schema.GroupVersionKind) string {
	return "managed/" + gvk.GroupKind().String()
}
