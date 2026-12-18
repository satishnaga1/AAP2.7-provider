package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"

	xpcontroller "github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
)

const (
	// AnnotationTriggers is a hash of the triggers used for the last launch.
	AnnotationTriggers = "native.aap.m.crossplane.io/launched-triggers"
	// AnnotationUncertain is set when a launch may or may not have happened.
	// Nothing is launched while it is present.
	AnnotationUncertain = "native.aap.m.crossplane.io/launch-uncertain"
	// AnnotationIgnored names launch inputs that AAP did not use.
	AnnotationIgnored = "native.aap.m.crossplane.io/ignored-fields"

	statusMissing  = "missing"
	activeInterval = 10 * time.Second
)

// run is a managed resource that launches something once.
type run interface {
	resource.ModernManaged
	Parameters() any
	Observation() *v1alpha1.RunObservation
}

// launch is what a run launches.
type launch struct {
	collection     string
	id             *int64
	name           *string
	organization   *string
	request        aap.LaunchRequest
	triggers       map[string]string
	cancelOnDelete bool
}

func launchOf(r run) launch {
	raw := func(e *runtime.RawExtension) json.RawMessage {
		if e == nil {
			return nil
		}
		return e.Raw
	}
	switch p := r.Parameters().(type) {
	case *v1alpha1.JobRunParameters:
		return launch{
			collection: "job_templates", id: p.JobTemplateID, name: p.JobTemplateName, organization: p.Organization,
			triggers: p.Triggers, cancelOnDelete: p.CancelOnDelete,
			request: aap.LaunchRequest{
				Inventory: p.InventoryID, Credentials: p.CredentialIDs, Limit: p.Limit, JobType: p.JobType,
				JobTags: p.JobTags, SkipTags: p.SkipTags, ExtraVars: raw(p.ExtraVars),
			},
		}
	case *v1alpha1.WorkflowRunParameters:
		return launch{
			collection: "workflow_job_templates", id: p.WorkflowJobTemplateID, name: p.WorkflowJobTemplateName, organization: p.Organization,
			triggers: p.Triggers, cancelOnDelete: p.CancelOnDelete,
			request: aap.LaunchRequest{
				Inventory: p.InventoryID, Limit: p.Limit, JobTags: p.JobTags, SkipTags: p.SkipTags, ExtraVars: raw(p.ExtraVars),
			},
		}
	}
	return launch{}
}

func setupRun[T run](mgr ctrl.Manager, o xpcontroller.Options, gvk schema.GroupVersionKind, of T) error {
	name := controllerName(gvk)
	track := usageTracker(mgr)
	r := managed.NewReconciler(mgr, resource.ManagedKind(gvk),
		managed.WithTypedExternalConnector[T](managed.TypedExternalConnectorFn[T](func(ctx context.Context, mg T) (managed.TypedExternalClient[T], error) {
			a, err := connect(ctx, mgr.GetClient(), track, mg)
			if err != nil {
				return nil, err
			}
			return &runClient[T]{aap: a}, nil
		})),
		// The external name is the job ID, which is only known after launch,
		// so the default "use the object name" initializer must not run.
		managed.WithInitializers(),
		managed.WithManagementPolicies(),
		managed.WithTimeout(90*time.Second),
		managed.WithPollInterval(o.PollInterval),
		// Poll running jobs often and finished jobs rarely.
		managed.WithPollIntervalHook(func(mg resource.Managed, d time.Duration) time.Duration {
			if j, ok := mg.(run); ok && aap.Active(j.Observation().Status) {
				return min(activeInterval, d)
			}
			return d
		}),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // Required by crossplane-runtime.
	)
	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(of).
		Complete(r)
}

type runClient[T run] struct{ aap *aap.Client }

// Disconnect closes the connection.
func (c *runClient[T]) Disconnect(context.Context) error {
	c.aap.Close()
	return nil
}

func triggersHash(t map[string]string) string {
	if t == nil {
		t = map[string]string{}
	}
	b, _ := json.Marshal(t) //nolint:errcheck // A string map always marshals, with sorted keys.
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// Observe reads the launched job.
func (c *runClient[T]) Observe(ctx context.Context, mg T) (managed.ExternalObservation, error) {
	ref, deleted := meta.GetExternalName(mg), meta.WasDeleted(mg)
	l, ann := launchOf(mg), mg.GetAnnotations()

	if deleted && (ref == "" || !l.cancelOnDelete) {
		return managed.ExternalObservation{}, nil // Leave the job alone.
	}
	if at := ann[AnnotationUncertain]; at != "" && !deleted {
		return managed.ExternalObservation{}, fmt.Errorf("a launch at %s may have started a job, so nothing more is launched: "+
			"check AAP, then either set annotation %s to the job ID (workflow_jobs/ID for a workflow) and remove %s, or only remove %s to launch again",
			at, meta.AnnotationKeyExternalName, AnnotationUncertain, AnnotationUncertain)
	}
	if ref == "" {
		return managed.ExternalObservation{}, nil
	}
	// Reporting "does not exist" sends a re-run through Create, which has the
	// reconciler's protection against launching twice. An adopted job has no
	// hash and is never re-run.
	if h := ann[AnnotationTriggers]; !deleted && h != "" && h != triggersHash(l.triggers) {
		return managed.ExternalObservation{}, nil
	}

	job, err := c.aap.GetJob(ctx, ref)
	if aap.IsNotFound(err) {
		if deleted {
			return managed.ExternalObservation{}, nil
		}
		// AAP may prune old jobs. That must not run the playbook again.
		mg.Observation().Status = statusMissing
		mg.SetConditions(xpv2.Unavailable().WithMessage("AAP no longer has job " + ref + "; change triggers to launch a new one"))
		return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, fmt.Errorf("cannot get job: %w", err)
	}
	if deleted && !aap.Active(job.Status) {
		return managed.ExternalObservation{}, nil
	}

	*mg.Observation() = v1alpha1.RunObservation{
		ID: job.ID, Name: job.Name, Status: job.Status, Explanation: job.Explanation,
		Started: job.Started, Finished: job.Finished,
	}
	switch {
	case job.Status == "successful":
		mg.SetConditions(xpv2.Available())
	case aap.Active(job.Status):
		mg.SetConditions(xpv2.Creating().WithMessage("Job " + ref + " is " + job.Status))
	default:
		mg.SetConditions(xpv2.Unavailable().WithMessage(strings.TrimSpace("Job " + ref + " is " + job.Status + ". " + job.Explanation)))
	}
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true}, nil
}

// Create launches the job.
func (c *runClient[T]) Create(ctx context.Context, mg T) (managed.ExternalCreation, error) {
	l := launchOf(mg)
	var id int64
	switch {
	case l.id != nil:
		id = *l.id
	case l.name != nil:
		q := url.Values{}
		if l.organization != nil {
			q.Set("organization__name", *l.organization)
		}
		var err error
		if id, err = c.aap.Find(ctx, l.collection, *l.name, q); err != nil {
			return managed.ExternalCreation{}, err
		}
	default:
		return managed.ExternalCreation{}, errors.New("set the ID or name of a template")
	}

	done, err := c.aap.Launch(ctx, l.collection, id, l.request)
	if err != nil {
		if aap.IsUncertain(err) {
			// The reconciler persists annotations even when Create fails.
			meta.SetExternalName(mg, "")
			meta.AddAnnotations(mg, map[string]string{
				AnnotationUncertain: time.Now().UTC().Format(time.RFC3339),
				AnnotationTriggers:  triggersHash(l.triggers),
			})
		}
		return managed.ExternalCreation{}, err
	}
	meta.SetExternalName(mg, done.Ref)
	meta.AddAnnotations(mg, map[string]string{
		AnnotationTriggers: triggersHash(l.triggers),
		AnnotationIgnored:  strings.Join(done.Ignored, ","),
	})
	return managed.ExternalCreation{}, nil
}

// Update is never needed: a launched job cannot be changed.
func (c *runClient[T]) Update(context.Context, T) (managed.ExternalUpdate, error) {
	return managed.ExternalUpdate{}, nil
}

// Delete is only reached for an active job with cancelOnDelete set.
func (c *runClient[T]) Delete(ctx context.Context, mg T) (managed.ExternalDelete, error) {
	return managed.ExternalDelete{}, c.aap.CancelJob(ctx, meta.GetExternalName(mg))
}
