package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	xpcontroller "github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
)

const notReadyInterval = 15 * time.Second

// object is a managed resource that mirrors an AAP object.
type object interface {
	resource.ModernManaged
	Parameters() any
	Observation() *v1alpha1.ObjectObservation
}

func setupObject[T object](mgr ctrl.Manager, o xpcontroller.Options, gvk schema.GroupVersionKind, k kind, of T) error {
	name := controllerName(gvk)
	track := usageTracker(mgr)
	r := managed.NewReconciler(mgr, resource.ManagedKind(gvk),
		managed.WithTypedExternalConnector[T](managed.TypedExternalConnectorFn[T](func(ctx context.Context, mg T) (managed.TypedExternalClient[T], error) {
			a, err := connect(ctx, mgr.GetClient(), track, mg)
			if err != nil {
				return nil, err
			}
			return &objectClient[T]{kind: k, aap: a, kube: mgr.GetClient()}, nil
		})),
		// The external name is the AAP ID, known only after creation.
		managed.WithInitializers(),
		managed.WithManagementPolicies(),
		managed.WithTimeout(90*time.Second),
		managed.WithPollInterval(o.PollInterval),
		managed.WithPollIntervalHook(func(mg resource.Managed, d time.Duration) time.Duration {
			if mg.GetCondition(xpv2.TypeReady).Status != corev1.ConditionTrue {
				return min(notReadyInterval, d)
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

// objectClient serves one reconcile. Observe leaves what must change in plan.
type objectClient[T object] struct {
	kind kind
	aap  *aap.Client
	kube client.Client
	plan plan
}

// plan is the difference between the desired and observed object.
type plan struct {
	patch         map[string]any
	links         []linkChange
	nodes         *nodePlan
	secretVersion string
}

type linkChange struct {
	path        string
	add, remove []int64
}

func (p plan) empty() bool { return len(p.patch) == 0 && len(p.links) == 0 && p.nodes == nil }

// desired is the desired state in API terms.
type desired struct {
	body          map[string]any
	links         map[string][]int64
	nodes         []v1alpha1.WorkflowNode // nil when not managed.
	org           string
	publicInputs  map[string]any
	secretVersion string
}

func (c *objectClient[T]) call(ctx context.Context, method, path string, q url.Values, in, out any) error {
	return c.aap.Call(ctx, c.kind.gateway, method, path, q, in, out)
}

func (c *objectClient[T]) path(id string) string { return c.kind.collection + "/" + id + "/" }

// Disconnect closes the connection.
func (c *objectClient[T]) Disconnect(context.Context) error {
	c.aap.Close()
	return nil
}

// Observe compares the object in AAP with the desired state.
func (c *objectClient[T]) Observe(ctx context.Context, mg T) (managed.ExternalObservation, error) {
	id := meta.GetExternalName(mg)
	if id == "" {
		return managed.ExternalObservation{}, nil
	}
	if n, err := strconv.ParseInt(id, 10, 64); err != nil || n < 1 {
		return managed.ExternalObservation{}, fmt.Errorf("external name %q is not an AAP ID", id)
	}
	if err := c.aap.Discover(ctx); err != nil {
		return managed.ExternalObservation{}, err
	}
	got := map[string]any{}
	err := c.call(ctx, http.MethodGet, c.path(id), nil, nil, &got)
	if aap.IsNotFound(err) {
		return managed.ExternalObservation{}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if meta.WasDeleted(mg) {
		// AAP deletes inventories in the background.
		return managed.ExternalObservation{ResourceExists: got["pending_deletion"] != true}, nil
	}

	obs := mg.Observation()
	obs.ID, _ = strconv.ParseInt(id, 10, 64) //nolint:errcheck // Checked above.
	if c.kind.syncs {
		obs.Status, _ = got["status"].(string) //nolint:errcheck // Empty is fine.
	}
	want, err := c.desired(ctx, mg)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if c.plan, err = c.diff(ctx, id, want, got, obs.SecretVersion); err != nil {
		return managed.ExternalObservation{}, err
	}
	upToDate := c.plan.empty()
	switch {
	case !upToDate:
		mg.SetConditions(xpv2.Creating().WithMessage("Changes are being applied"))
	case c.kind.syncs && !synced(obs.Status):
		if aap.Active(obs.Status) || obs.Status == "never updated" {
			mg.SetConditions(xpv2.Creating().WithMessage("Last sync is " + obs.Status))
		} else {
			mg.SetConditions(xpv2.Unavailable().WithMessage("Last sync is " + obs.Status + "; see the project in AAP"))
		}
	default:
		mg.SetConditions(xpv2.Available())
	}
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: upToDate}, nil
}

func synced(status string) bool { return status == "successful" || status == "ok" }

// Create creates the object. Links and steps follow in the next reconcile.
func (c *objectClient[T]) Create(ctx context.Context, mg T) (managed.ExternalCreation, error) {
	want, err := c.desired(ctx, mg)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	var res struct {
		ID int64 `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, c.kind.collection+"/", nil, want.body, &res); err != nil {
		var s *aap.StatusError
		if errors.As(err, &s) && s.Code == http.StatusBadRequest && strings.Contains(s.Body, "already exists") {
			// Never adopt silently: deleting the resource would delete an
			// object that someone else made.
			return managed.ExternalCreation{}, fmt.Errorf("%w; to manage the existing object, set annotation %s to its AAP ID",
				err, meta.AnnotationKeyExternalName)
		}
		return managed.ExternalCreation{}, err
	}
	if res.ID == 0 {
		return managed.ExternalCreation{}, errors.New("AAP returned no ID for the new object")
	}
	meta.SetExternalName(mg, strconv.FormatInt(res.ID, 10))
	return managed.ExternalCreation{}, nil
}

// Update applies the plan made by Observe.
func (c *objectClient[T]) Update(ctx context.Context, mg T) (managed.ExternalUpdate, error) {
	base := c.path(meta.GetExternalName(mg))
	if len(c.plan.patch) > 0 {
		if err := c.call(ctx, http.MethodPatch, base, nil, c.plan.patch, nil); err != nil {
			return managed.ExternalUpdate{}, err
		}
		mg.Observation().SecretVersion = c.plan.secretVersion
	}
	for _, l := range c.plan.links {
		if err := c.link(ctx, base+l.path, l.add, l.remove); err != nil {
			return managed.ExternalUpdate{}, err
		}
	}
	if c.plan.nodes != nil {
		return managed.ExternalUpdate{}, c.applyNodes(ctx, base, c.plan.nodes)
	}
	return managed.ExternalUpdate{}, nil
}

// Delete deletes the object.
func (c *objectClient[T]) Delete(ctx context.Context, mg T) (managed.ExternalDelete, error) {
	err := c.call(ctx, http.MethodDelete, c.path(meta.GetExternalName(mg)), nil, nil, nil)
	if aap.IsNotFound(err) {
		err = nil
	}
	return managed.ExternalDelete{}, err
}

// link removes before it adds, since a job template cannot hold two
// credentials of the same type.
func (c *objectClient[T]) link(ctx context.Context, path string, add, remove []int64) error {
	for _, id := range remove {
		if err := c.call(ctx, http.MethodPost, path, nil, map[string]any{"id": id, "disassociate": true}, nil); err != nil {
			return err
		}
	}
	for _, id := range add {
		if err := c.call(ctx, http.MethodPost, path, nil, map[string]any{"id": id}, nil); err != nil {
			return err
		}
	}
	return nil
}

// toBody converts parameters to an API body: camel case keys become snake case
// and text fields become JSON text.
func toBody(params any) (map[string]any, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	in := map[string]any{}
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		k = snake(k)
		if jsonText[k] {
			t, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			v = string(t)
		}
		out[k] = v
	}
	return out, nil
}

func snake(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// resolveRefs replaces names with IDs.
func (c *objectClient[T]) resolveRefs(ctx context.Context, body map[string]any, refs map[string]string, org string) error {
	for _, f := range slices.Sorted(maps.Keys(refs)) {
		name, ok := body[f].(string)
		if !ok {
			continue
		}
		if name == "" {
			body[f] = nil // Clears the field in AAP.
			continue
		}
		id, err := c.find(ctx, refs[f], name, org, 0)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		body[f] = id
	}
	return nil
}

// resolveUnified sets unified_job_template from the one field in unifiedRefs.
func (c *objectClient[T]) resolveUnified(ctx context.Context, body map[string]any, org string) error {
	found := false
	for _, f := range slices.Sorted(maps.Keys(unifiedRefs)) {
		name, ok := body[f].(string)
		if !ok {
			continue
		}
		if found {
			return errors.New("set only one of jobTemplate, workflowJobTemplate, project or inventorySource")
		}
		found = true
		id, err := c.find(ctx, unifiedRefs[f], name, org, 0)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		delete(body, f)
		body["unified_job_template"] = id
	}
	if !found {
		return errors.New("set one of jobTemplate, workflowJobTemplate, project or inventorySource")
	}
	return nil
}

// find returns the ID of the named object. It prefers the given organization,
// then falls back to all that the token can see.
func (c *objectClient[T]) find(ctx context.Context, collection, name, org string, inventory int64) (int64, error) {
	filter := url.Values{}
	if inventory != 0 {
		filter.Set("inventory", strconv.FormatInt(inventory, 10))
	}
	if org != "" && orgScoped[collection] {
		filter.Set("organization__name", org)
		id, err := c.aap.Find(ctx, collection, name, filter)
		if !errors.Is(err, aap.ErrNoMatch) {
			return id, err
		}
		filter.Del("organization__name")
	}
	return c.aap.Find(ctx, collection, name, filter)
}

func (c *objectClient[T]) desired(ctx context.Context, mg T) (desired, error) {
	body, err := toBody(mg.Parameters())
	if err != nil {
		return desired{}, err
	}
	d := desired{body: body, links: map[string][]int64{}}
	d.org, _ = body["organization"].(string) //nolint:errcheck // Empty is fine.
	if c.kind.scopeOnly {
		delete(body, "organization")
	}
	if c.kind.unified {
		if err := c.resolveUnified(ctx, body, d.org); err != nil {
			return desired{}, err
		}
	}
	if err := c.resolveRefs(ctx, body, c.kind.refs, d.org); err != nil {
		return desired{}, err
	}
	for f, collection := range c.kind.links {
		names, managedHere := body[f].([]any)
		delete(body, f)
		if !managedHere {
			continue
		}
		inventory, _ := body["inventory"].(int64) //nolint:errcheck // Zero means no filter.
		if collection == "credentials" {
			inventory = 0
		}
		ids := []int64{}
		for _, n := range names {
			id, err := c.find(ctx, collection, fmt.Sprint(n), d.org, inventory)
			if err != nil {
				return desired{}, fmt.Errorf("%s: %w", f, err)
			}
			ids = append(ids, id)
		}
		d.links[f] = ids
	}
	if w, ok := mg.Parameters().(*v1alpha1.WorkflowJobTemplateParameters); ok {
		delete(body, "nodes")
		d.nodes = w.Nodes
	}
	if p, ok := mg.Parameters().(*v1alpha1.CredentialParameters); ok {
		if err := c.credentialInputs(ctx, mg.GetNamespace(), p, &d); err != nil {
			return desired{}, err
		}
	}
	return d, nil
}

// credentialInputs merges the Secret into the inputs.
func (c *objectClient[T]) credentialInputs(ctx context.Context, namespace string, p *v1alpha1.CredentialParameters, d *desired) error {
	delete(d.body, "inputs_secret_ref")
	d.publicInputs, _ = d.body["inputs"].(map[string]any) //nolint:errcheck // Nil is fine.
	inputs := map[string]any{}
	maps.Copy(inputs, d.publicInputs)
	if p.InputsSecretRef != nil {
		s := &corev1.Secret{}
		if err := c.kube.Get(ctx, types.NamespacedName{Namespace: namespace, Name: p.InputsSecretRef.Name}, s); err != nil {
			return fmt.Errorf("cannot get inputsSecretRef: %w", err)
		}
		for k, v := range s.Data {
			inputs[k] = string(v)
		}
		d.secretVersion = string(s.UID) + "/" + s.ResourceVersion
	}
	d.body["inputs"] = inputs
	return nil
}

func (c *objectClient[T]) diff(ctx context.Context, id string, want desired, got map[string]any, sentSecret string) (plan, error) {
	p := plan{patch: map[string]any{}, secretVersion: want.secretVersion}
	for f, w := range want.body {
		if f == "inputs" {
			// AAP hides secret inputs, so compare the public ones and the
			// version of the Secret.
			have, _ := got[f].(map[string]any) //nolint:errcheck // Nil is fine.
			same := want.secretVersion == sentSecret
			for k, v := range want.publicInputs {
				same = same && equal(v, have[k])
			}
			if !same {
				p.patch[f] = w
			}
			continue
		}
		if jsonText[f] {
			if !equalText(w, got[f]) {
				p.patch[f] = w
			}
			continue
		}
		if !equal(w, got[f]) {
			p.patch[f] = w
		}
	}
	for _, f := range slices.Sorted(maps.Keys(want.links)) {
		items, err := c.aap.List(ctx, c.path(id)+f+"/")
		if err != nil {
			return plan{}, err
		}
		have := make([]int64, 0, len(items))
		for _, i := range items {
			have = append(have, aap.ID(i["id"]))
		}
		if add, remove := missing(want.links[f], have), missing(have, want.links[f]); len(add)+len(remove) > 0 {
			p.links = append(p.links, linkChange{path: f + "/", add: add, remove: remove})
		}
	}
	if want.nodes != nil {
		n, err := c.planNodes(ctx, id, want.nodes, want.org)
		if err != nil {
			return plan{}, err
		}
		p.nodes = n
	}
	return p, nil
}

// missing returns the unique items of a that are not in b.
func missing(a, b []int64) []int64 {
	var out []int64
	for _, x := range a {
		if !slices.Contains(b, x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// equal compares JSON values. AAP returns null for some empty values.
func equal(want, got any) bool {
	if got == nil {
		switch w := want.(type) {
		case nil:
			return true
		case string:
			return w == ""
		case map[string]any:
			return len(w) == 0
		}
		return false
	}
	return reflect.DeepEqual(normalize(want), normalize(got))
}

func normalize(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

// equalText compares JSON or YAML text by meaning.
func equalText(want, got any) bool {
	parse := func(v any) any {
		s, _ := v.(string) //nolint:errcheck // Empty is fine.
		var out any
		if err := yaml.Unmarshal([]byte(s), &out); err != nil {
			return s
		}
		if out == nil {
			return map[string]any{}
		}
		return out
	}
	return reflect.DeepEqual(parse(want), parse(got))
}
