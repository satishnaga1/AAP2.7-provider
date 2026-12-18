package controller

import (
	"context"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
	"github.com/rajesh144254/provider-aap/test/mockaap/server"
)

type env struct {
	t    *testing.T
	mock *server.Server
	url  string
	kube client.Client
}

func newEnv(t *testing.T) *env {
	t.Helper()
	m := server.New(0)
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return &env{t: t, mock: m, url: srv.URL, kube: fake.NewClientBuilder().Build()}
}

// reconcile does what the managed reconciler does once. It reports whether
// anything had to change.
func reconcile[T object](e *env, k kind, mg T) (bool, error) {
	e.t.Helper()
	a, err := aap.New([]byte(`{"host":"` + e.url + `","token":"` + server.Token + `"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	c, ctx := &objectClient[T]{kind: k, aap: a, kube: e.kube}, context.Background()
	o, err := c.Observe(ctx, mg)
	switch {
	case err != nil:
		return false, err
	case meta.WasDeleted(mg) && o.ResourceExists:
		_, err = c.Delete(ctx, mg)
		return true, err
	case !o.ResourceExists:
		_, err = c.Create(ctx, mg)
		return true, err
	case !o.ResourceUpToDate:
		_, err = c.Update(ctx, mg)
		return true, err
	}
	return false, nil
}

// settle reconciles until nothing changes, and fails if that takes too long.
func settle[T object](e *env, k kind, mg T) int {
	e.t.Helper()
	for range 5 {
		changed, err := reconcile(e, k, mg)
		if err != nil {
			e.t.Fatal(err)
		}
		if !changed {
			if mg.GetCondition(xpv2.TypeReady).Status != corev1.ConditionTrue {
				e.t.Fatalf("%T settled but is not ready: %+v", mg, mg.GetCondition(xpv2.TypeReady))
			}
			id, _ := strconv.Atoi(meta.GetExternalName(mg))
			return id
		}
	}
	e.t.Fatalf("%T never settles; log:\n%s", mg, strings.Join(e.mock.Log(), "\n"))
	return 0
}

func vars(s string) *runtime.RawExtension { return &runtime.RawExtension{Raw: []byte(s)} }

func project() *v1alpha1.Project {
	p := &v1alpha1.Project{}
	p.Spec.ForProvider = v1alpha1.ProjectParameters{Name: "p", Organization: "Default", ScmType: "git", ScmURL: "https://example.com/x.git"}
	return p
}

func inventory() *v1alpha1.Inventory {
	i := &v1alpha1.Inventory{}
	i.Spec.ForProvider = v1alpha1.InventoryParameters{Name: "i", Organization: "Default", Variables: vars(`{"a":1,"b":{"c":[true]}}`)}
	return i
}

func host(name string) *v1alpha1.Host {
	h := &v1alpha1.Host{}
	h.Spec.ForProvider = v1alpha1.HostParameters{Name: name, Inventory: "i", Organization: ptr("Default")}
	return h
}

func TestInventoryLifecycle(t *testing.T) {
	e, i := newEnv(t), inventory()
	id := settle(e, inventoryKind, i)

	// The same variables as YAML are not drift.
	e.mock.Edit("inventories", id, func(o map[string]any) { o["variables"] = "---\nb:\n  c: [true]\na: 1\n" })
	if changed, err := reconcile(e, inventoryKind, i); changed || err != nil {
		t.Fatalf("YAML formatting counted as drift: %v %v", changed, err)
	}
	// Real drift is corrected, and fields that are not set are left alone.
	e.mock.Edit("inventories", id, func(o map[string]any) { o["name"], o["description"] = "renamed", "by hand" })
	settle(e, inventoryKind, i)
	if o := e.mock.Get("inventories", id); o["name"] != "i" || o["description"] != "by hand" {
		t.Fatalf("got %v", o)
	}
	i.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	if _, err := reconcile(e, inventoryKind, i); err != nil || e.mock.Get("inventories", id) != nil {
		t.Fatalf("not deleted: %v", err)
	}
}

func TestExistingObjectIsNotAdopted(t *testing.T) {
	e := newEnv(t)
	id := settle(e, inventoryKind, inventory())
	second := inventory()
	_, err := reconcile(e, inventoryKind, second)
	if err == nil || !strings.Contains(err.Error(), meta.AnnotationKeyExternalName) || meta.GetExternalName(second) != "" {
		t.Fatalf("got %v", err)
	}
	// Adopting on purpose works.
	meta.SetExternalName(second, strconv.Itoa(id))
	if settle(e, inventoryKind, second) != id {
		t.Fatal("not adopted")
	}
}

func TestOrganizationUsesGateway(t *testing.T) {
	e, o := newEnv(t), &v1alpha1.Organization{}
	o.Spec.ForProvider.Name = "Team A"
	settle(e, organizationKind, o) // The mock refuses this on the controller API.
}

func TestJobTemplateWaitsForProjectAndManagesCredentials(t *testing.T) {
	e := newEnv(t)
	j := &v1alpha1.JobTemplate{}
	j.Spec.ForProvider = v1alpha1.JobTemplateParameters{
		Name: "j", Organization: ptr("Default"), Project: "p", Playbook: "x.yml", Inventory: ptr("i"),
		Credentials: []string{"c1"}, AskLimitOnLaunch: ptr(true), ExtraVars: vars(`{"x":"y"}`),
	}
	if _, err := reconcile(e, jobTemplateKind, j); err == nil || !strings.Contains(err.Error(), "inventory") && !strings.Contains(err.Error(), "project") {
		t.Fatalf("want a missing reference, got %v", err)
	}
	settle(e, projectKind, project())
	settle(e, inventoryKind, inventory())
	ids := map[string]int{}
	for _, n := range []string{"c1", "c2"} {
		c := &v1alpha1.Credential{}
		c.Spec.ForProvider = v1alpha1.CredentialParameters{Name: n, Organization: "Default", CredentialType: "Machine"}
		ids[n] = settle(e, credentialKind, c)
	}
	settle(e, jobTemplateKind, j)
	j.Spec.ForProvider.Credentials = []string{"c2"}
	settle(e, jobTemplateKind, j)
	log := e.mock.Log()
	if n := len(log); !strings.HasPrefix(log[n-2], "UNLINK") || !strings.HasSuffix(log[n-1], strconv.Itoa(ids["c2"])) {
		t.Fatalf("want remove then add, got %v", log[n-2:])
	}
	// Unset leaves credentials alone; an empty list removes them.
	before := len(e.mock.Log())
	j.Spec.ForProvider.Credentials = nil
	settle(e, jobTemplateKind, j)
	if len(e.mock.Log()) != before {
		t.Fatal("unset credentials were changed")
	}
	j.Spec.ForProvider.Credentials = []string{}
	settle(e, jobTemplateKind, j)
	if len(e.mock.Log()) != before+1 {
		t.Fatal("empty credentials were not removed")
	}
}

func TestCredentialSecret(t *testing.T) {
	e := newEnv(t)
	s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "s", Namespace: "ns"}, Data: map[string][]byte{"password": []byte("one")}}
	if err := e.kube.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c := &v1alpha1.Credential{ObjectMeta: metav1.ObjectMeta{Namespace: "ns"}}
	c.Spec.ForProvider = v1alpha1.CredentialParameters{
		Name: "c", Organization: "Default", CredentialType: "Machine",
		Inputs: vars(`{"username":"u"}`), InputsSecretRef: &xpv2.LocalSecretReference{Name: "s"},
	}
	id := settle(e, credentialKind, c)
	stored := func() (in map[string]any) {
		e.mock.Edit("credentials", id, func(o map[string]any) { in = o["inputs"].(map[string]any) })
		return in
	}
	if in := stored(); in["password"] != "one" || in["username"] != "u" {
		t.Fatalf("got %v", in)
	}
	s.Data["password"] = []byte("two")
	if err := e.kube.Update(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	settle(e, credentialKind, c)
	if in := stored(); in["password"] != "two" || in["username"] != "u" {
		t.Fatalf("rotated secret not sent: %v", in)
	}
}

func TestGroupHosts(t *testing.T) {
	e := newEnv(t)
	settle(e, inventoryKind, inventory())
	names := []string{"h1", "h2", "h3", "h4", "h5"} // More than one page.
	for _, n := range names {
		settle(e, hostKind, host(n))
	}
	g := &v1alpha1.Group{}
	g.Spec.ForProvider = v1alpha1.GroupParameters{Name: "g", Inventory: "i", Hosts: names}
	settle(e, groupKind, g)
	g.Spec.ForProvider.Hosts = names[:1]
	settle(e, groupKind, g)
	n := 0
	for _, l := range e.mock.Log() {
		if strings.HasPrefix(l, "UNLINK groups") {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("want 4 hosts removed, got %d", n)
	}
}

func TestWorkflowNodes(t *testing.T) {
	e, w := newEnv(t), &v1alpha1.WorkflowJobTemplate{}
	node := func(id, jt string, success ...string) v1alpha1.WorkflowNode {
		return v1alpha1.WorkflowNode{Identifier: id, JobTemplate: &jt, SuccessNodes: success}
	}
	first := node("a", "hello-world", "b")
	first.FailureNodes, first.ExtraData = []string{"c"}, vars(`{"k":1}`)
	w.Spec.ForProvider = v1alpha1.WorkflowJobTemplateParameters{Name: "w", Organization: "Default", Nodes: []v1alpha1.WorkflowNode{
		first, node("b", "no-prompts"), node("c", "always-fails"),
	}}
	id := settle(e, workflowJobTemplateKind, w)
	graph := func() []string {
		names, out := map[int]string{}, []string{}
		nodes := []map[string]any{}
		for i := range 200 {
			if n := e.mock.Get("workflow_job_template_nodes", i); n != nil && n["workflow_job_template"] == float64(id) {
				names[i], nodes = n["identifier"].(string), append(nodes, n)
			}
		}
		for _, n := range nodes {
			out = append(out, n["identifier"].(string))
			for _, k := range edges {
				for _, to := range n[k].([]int) {
					out = append(out, n["identifier"].(string)+" "+k[:1]+" "+names[to])
				}
			}
		}
		slices.Sort(out)
		return out
	}
	if got := strings.Join(graph(), ","); got != "a,a f c,a s b,b,c" {
		t.Fatal(got)
	}
	// Reverse a link, drop a step, add one, and change what one runs.
	w.Spec.ForProvider.Nodes = []v1alpha1.WorkflowNode{node("b", "hello-world", "a", "d"), node("a", "hello-world"), node("d", "no-prompts")}
	settle(e, workflowJobTemplateKind, w)
	if got := strings.Join(graph(), ","); got != "a,b,b s a,b s d,d" {
		t.Fatal(got)
	}
	// Unset leaves the steps alone.
	w.Spec.ForProvider.Nodes = nil
	settle(e, workflowJobTemplateKind, w)
	if got := len(graph()); got != 5 {
		t.Fatal("steps changed")
	}
	for name, bad := range map[string][]v1alpha1.WorkflowNode{
		"twice":         {node("a", "hello-world"), node("a", "hello-world")},
		"is not a node": {node("a", "hello-world", "zz")},
		"set one of":    {{Identifier: "a"}},
	} {
		w.Spec.ForProvider.Nodes = bad
		if _, err := reconcile(e, workflowJobTemplateKind, w); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestOtherKindsSettle(t *testing.T) {
	e := newEnv(t)
	settle(e, projectKind, project())
	settle(e, inventoryKind, inventory())
	ee := &v1alpha1.ExecutionEnvironment{}
	ee.Spec.ForProvider = v1alpha1.ExecutionEnvironmentParameters{Name: "ee", Image: "quay.io/x/y:1", Pull: ptr("missing")}
	settle(e, executionEnvironmentKind, ee)
	src := &v1alpha1.InventorySource{}
	src.Spec.ForProvider = v1alpha1.InventorySourceParameters{
		Name: "s", Inventory: "i", Source: "scm", SourceProject: ptr("p"), SourcePath: ptr("hosts.yml"), SourceVars: vars(`{"a":"b"}`),
	}
	settle(e, inventorySourceKind, src)
	for _, p := range []v1alpha1.ScheduleParameters{
		{Name: "job", JobTemplate: ptr("hello-world"), ExtraData: vars(`{"a":1}`)},
		{Name: "workflow", WorkflowJobTemplate: ptr("hello-workflow"), Enabled: ptr(false)},
		{Name: "sync", InventorySource: ptr("s")},
	} {
		p.Rrule = "DTSTART;TZID=UTC:20270101T020000 RRULE:FREQ=DAILY;INTERVAL=1"
		s := &v1alpha1.Schedule{}
		s.Spec.ForProvider = p
		settle(e, scheduleKind, s)
	}
}

func TestWorkflowRun(t *testing.T) {
	e, w := newEnv(t), &v1alpha1.WorkflowRun{}
	w.Spec.ForProvider = v1alpha1.WorkflowRunParameters{WorkflowJobTemplateName: ptr("hello-workflow"), ExtraVars: vars(`{"a":1}`)}
	a, err := aap.New([]byte(`{"host":"` + e.url + `","token":"` + server.Token + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	c, ctx := &runClient[*v1alpha1.WorkflowRun]{aap: a}, context.Background()
	if _, err := c.Create(ctx, w); err != nil || !strings.HasPrefix(meta.GetExternalName(w), "workflow_jobs/") {
		t.Fatalf("%v %q", err, meta.GetExternalName(w))
	}
	o, err := c.Observe(ctx, w)
	if err != nil || !o.ResourceExists || w.GetCondition(xpv2.TypeReady).Status != corev1.ConditionTrue {
		t.Fatalf("%+v %v", o, err)
	}
	// A workflow that does not prompt for a limit must not run on every host.
	w.Spec.ForProvider.Limit = ptr("web01")
	if _, err := c.Create(ctx, w); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("got %v", err)
	}
}

func TestSnake(t *testing.T) {
	for in, want := range map[string]string{"scmUrl": "scm_url", "askSkipTagsOnLaunch": "ask_skip_tags_on_launch", "name": "name"} {
		if got := snake(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
