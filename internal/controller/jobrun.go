// Package controller holds the provider's controllers.
package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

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

// SetupJobRun adds the JobRun controller to the manager.
func SetupJobRun(mgr ctrl.Manager, o xpcontroller.Options) error {
	name := managed.ControllerName(v1alpha1.JobRunKind.GroupKind().String())
	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.JobRunKind),
		managed.WithTypedExternalConnector[*v1alpha1.JobRun](&connector{
			kube:  mgr.GetClient(),
			track: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}).Track,
		}),
		// The external name is the job ID, which is only known after launch,
		// so the default "use the object name" initializer must not run.
		managed.WithInitializers(),
		managed.WithManagementPolicies(),
		managed.WithTimeout(90*time.Second),
		managed.WithPollInterval(o.PollInterval),
		managed.WithPollIntervalHook(pollInterval),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // Required by crossplane-runtime.
	)
	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.JobRun{}).
		Complete(r)
}

// pollInterval polls running jobs often and finished jobs rarely.
func pollInterval(mg resource.Managed, d time.Duration) time.Duration {
	if j, ok := mg.(*v1alpha1.JobRun); ok && aap.Active(j.Status.AtProvider.Status) {
		return min(activeInterval, d)
	}
	return d
}

type connector struct {
	kube  client.Client
	track func(context.Context, resource.ModernManaged) error
}

func (c *connector) Connect(ctx context.Context, j *v1alpha1.JobRun) (managed.TypedExternalClient[*v1alpha1.JobRun], error) {
	if err := c.track(ctx, j); err != nil {
		return nil, fmt.Errorf("cannot track provider config usage: %w", err)
	}
	ref := j.GetProviderConfigReference()
	var sel xpv2.SecretKeySelector
	switch ref.Kind {
	case v1alpha1.ProviderConfigKind.Kind:
		pc := &v1alpha1.ProviderConfig{}
		if err := c.kube.Get(ctx, types.NamespacedName{Namespace: j.GetNamespace(), Name: ref.Name}, pc); err != nil {
			return nil, fmt.Errorf("cannot get ProviderConfig: %w", err)
		}
		// Always the JobRun's own namespace, so tenants cannot reach others' secrets.
		sel = *pc.Spec.Credentials.SecretRef.ToSecretKeySelector(j.GetNamespace())
	case v1alpha1.ClusterProviderConfigKind.Kind:
		pc := &v1alpha1.ClusterProviderConfig{}
		if err := c.kube.Get(ctx, types.NamespacedName{Name: ref.Name}, pc); err != nil {
			return nil, fmt.Errorf("cannot get ClusterProviderConfig: %w", err)
		}
		sel = pc.Spec.Credentials.SecretRef
	default:
		return nil, fmt.Errorf("providerConfigRef.kind %q is not supported", ref.Kind)
	}
	s := &corev1.Secret{}
	if err := c.kube.Get(ctx, types.NamespacedName{Namespace: sel.Namespace, Name: sel.Name}, s); err != nil {
		return nil, fmt.Errorf("cannot get credentials secret: %w", err)
	}
	raw, ok := s.Data[sel.Key]
	if !ok {
		return nil, fmt.Errorf("secret %s/%s has no key %q", sel.Namespace, sel.Name, sel.Key)
	}
	a, err := aap.New(raw)
	if err != nil {
		return nil, err
	}
	return &external{aap: a}, nil
}

type external struct{ aap *aap.Client }

func (e *external) Disconnect(context.Context) error {
	e.aap.Close()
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

func (e *external) Observe(ctx context.Context, j *v1alpha1.JobRun) (managed.ExternalObservation, error) {
	ref, deleted := meta.GetExternalName(j), meta.WasDeleted(j)
	ann := j.GetAnnotations()

	if deleted && (ref == "" || !j.Spec.ForProvider.CancelOnDelete) {
		return managed.ExternalObservation{}, nil // Leave the job alone.
	}
	if at := ann[AnnotationUncertain]; at != "" && !deleted {
		return managed.ExternalObservation{}, fmt.Errorf("a launch at %s may have started a job, so nothing more is launched: "+
			"check AAP, then either set annotation %s to the job ID and remove %s, or only remove %s to launch again",
			at, meta.AnnotationKeyExternalName, AnnotationUncertain, AnnotationUncertain)
	}
	if ref == "" {
		return managed.ExternalObservation{}, nil
	}
	// Reporting "does not exist" sends a re-run through Create, which has the
	// reconciler's protection against launching twice. An adopted job has no
	// hash and is never re-run.
	if h := ann[AnnotationTriggers]; !deleted && h != "" && h != triggersHash(j.Spec.ForProvider.Triggers) {
		return managed.ExternalObservation{}, nil
	}

	job, err := e.aap.GetJob(ctx, ref)
	if aap.IsNotFound(err) {
		if deleted {
			return managed.ExternalObservation{}, nil
		}
		// AAP may prune old jobs. That must not run the playbook again.
		j.Status.AtProvider.Status = statusMissing
		j.SetConditions(xpv2.Unavailable().WithMessage("AAP no longer has job " + ref + "; change triggers to launch a new one"))
		return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, fmt.Errorf("cannot get job: %w", err)
	}
	if deleted && !aap.Active(job.Status) {
		return managed.ExternalObservation{}, nil
	}

	j.Status.AtProvider = v1alpha1.JobRunObservation{
		ID: job.ID, Name: job.Name, Status: job.Status, Explanation: job.Explanation,
		Started: job.Started, Finished: job.Finished,
	}
	switch {
	case job.Status == "successful":
		j.SetConditions(xpv2.Available())
	case aap.Active(job.Status):
		j.SetConditions(xpv2.Creating().WithMessage("Job " + ref + " is " + job.Status))
	default:
		j.SetConditions(xpv2.Unavailable().WithMessage(strings.TrimSpace("Job " + ref + " is " + job.Status + ". " + job.Explanation)))
	}
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: true}, nil
}

func (e *external) Create(ctx context.Context, j *v1alpha1.JobRun) (managed.ExternalCreation, error) {
	p := j.Spec.ForProvider
	var id int64
	switch {
	case p.JobTemplateID != nil:
		id = *p.JobTemplateID
	case p.JobTemplateName != nil:
		org := ""
		if p.Organization != nil {
			org = *p.Organization
		}
		var err error
		if id, err = e.aap.FindJobTemplate(ctx, *p.JobTemplateName, org); err != nil {
			return managed.ExternalCreation{}, err
		}
	default:
		return managed.ExternalCreation{}, errors.New("set jobTemplateId or jobTemplateName")
	}

	req := aap.LaunchRequest{
		Inventory: p.InventoryID, Credentials: p.CredentialIDs, Limit: p.Limit,
		JobType: p.JobType, JobTags: p.JobTags, SkipTags: p.SkipTags,
	}
	if p.ExtraVars != nil {
		req.ExtraVars = p.ExtraVars.Raw
	}
	l, err := e.aap.Launch(ctx, id, req)
	if err != nil {
		if aap.IsUncertain(err) {
			// The reconciler persists annotations even when Create fails.
			meta.SetExternalName(j, "")
			meta.AddAnnotations(j, map[string]string{
				AnnotationUncertain: time.Now().UTC().Format(time.RFC3339),
				AnnotationTriggers:  triggersHash(p.Triggers),
			})
		}
		return managed.ExternalCreation{}, err
	}
	meta.SetExternalName(j, l.Ref)
	meta.AddAnnotations(j, map[string]string{
		AnnotationTriggers: triggersHash(p.Triggers),
		AnnotationIgnored:  strings.Join(l.Ignored, ","),
	})
	return managed.ExternalCreation{}, nil
}

// Update is never needed: a launched job cannot be changed.
func (e *external) Update(context.Context, *v1alpha1.JobRun) (managed.ExternalUpdate, error) {
	return managed.ExternalUpdate{}, nil
}

// Delete is only reached for an active job with cancelOnDelete set.
func (e *external) Delete(ctx context.Context, j *v1alpha1.JobRun) (managed.ExternalDelete, error) {
	return managed.ExternalDelete{}, e.aap.CancelJob(ctx, meta.GetExternalName(j))
}
