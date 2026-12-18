package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
)

type fakeAAP struct {
	launches, cancels int
	launchCode        int
	launchBody        string
	prompts           string
	jobStatus         string
	lastBody          string
}

func (f *fakeAAP) client(t *testing.T) *runClient[*v1alpha1.JobRun] {
	t.Helper()
	mux := http.NewServeMux()
	say := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }
	}
	mux.HandleFunc("GET /api/{$}", say(`{"apis":{"controller":"/api/controller/","gateway":"/api/gateway/"}}`))
	mux.HandleFunc("GET /api/controller/{$}", say(`{"current_version":"/api/controller/v2/"}`))
	mux.HandleFunc("GET /api/controller/v2/job_templates/{$}", func(w http.ResponseWriter, r *http.Request) {
		n := map[string]int{"one": 1, "two": 2}[r.URL.Query().Get("name")]
		fmt.Fprintf(w, `{"count":%d,"results":[%s]}`, n, strings.TrimSuffix(strings.Repeat(`{"id":7},`, n), ","))
	})
	mux.HandleFunc("GET /api/controller/v2/job_templates/7/launch/", say(f.prompts))
	mux.HandleFunc("POST /api/controller/v2/job_templates/7/launch/", func(w http.ResponseWriter, r *http.Request) {
		f.launches++
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		f.lastBody = string(b[:n])
		w.WriteHeader(f.launchCode)
		fmt.Fprint(w, f.launchBody)
	})
	mux.HandleFunc("GET /api/controller/v2/jobs/42/", func(w http.ResponseWriter, _ *http.Request) {
		if f.jobStatus == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"id":42,"status":%q,"finished":null}`, f.jobStatus)
	})
	mux.HandleFunc("POST /api/controller/v2/jobs/42/cancel/", func(w http.ResponseWriter, _ *http.Request) {
		f.cancels++
		w.WriteHeader(http.StatusAccepted)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := aap.New([]byte(`{"host":"` + srv.URL + `","token":"tok"}`))
	if err != nil {
		t.Fatal(err)
	}
	return &runClient[*v1alpha1.JobRun]{aap: c}
}

func ptr[T any](v T) *T { return &v }

func jobRun(triggers map[string]string) *v1alpha1.JobRun {
	return &v1alpha1.JobRun{Spec: v1alpha1.JobRunSpec{ForProvider: v1alpha1.JobRunParameters{JobTemplateID: ptr(int64(7)), Triggers: triggers}}}
}

func good() *fakeAAP {
	return &fakeAAP{launchCode: 201, launchBody: `{"id":42,"type":"job"}`, prompts: `{}`, jobStatus: "successful"}
}

func TestLaunchThenRerunOnlyOnTriggerChange(t *testing.T) {
	ctx, f := context.Background(), good()
	e, j := f.client(t), jobRun(map[string]string{"run": "1"})

	if o, err := e.Observe(ctx, j); err != nil || o.ResourceExists {
		t.Fatalf("before launch: %+v %v", o, err)
	}
	if _, err := e.Create(ctx, j); err != nil {
		t.Fatal(err)
	}
	if got := meta.GetExternalName(j); got != "42" {
		t.Fatalf("external name %q", got)
	}
	j.Spec.ForProvider.JobTags = ptr("changed")
	if o, err := e.Observe(ctx, j); err != nil || !o.ResourceExists || !o.ResourceUpToDate {
		t.Fatalf("after launch: %+v %v", o, err)
	}
	if c := j.GetCondition(xpv2.TypeReady); c.Status != corev1.ConditionTrue {
		t.Fatalf("not ready: %+v", c)
	}
	j.Spec.ForProvider.Triggers["run"] = "2"
	if o, err := e.Observe(ctx, j); err != nil || o.ResourceExists {
		t.Fatalf("trigger change must relaunch: %+v %v", o, err)
	}
}

func TestReadyReflectsJobStatus(t *testing.T) {
	for status, want := range map[string]corev1.ConditionStatus{
		"pending": corev1.ConditionFalse, "running": corev1.ConditionFalse, "successful": corev1.ConditionTrue,
		"failed": corev1.ConditionFalse, "canceled": corev1.ConditionFalse, "error": corev1.ConditionFalse,
	} {
		f := good()
		f.jobStatus = status
		j := jobRun(nil)
		meta.SetExternalName(j, "42")
		if _, err := f.client(t).Observe(context.Background(), j); err != nil {
			t.Fatal(err)
		}
		if got := j.GetCondition(xpv2.TypeReady).Status; got != want {
			t.Errorf("%s: ready=%s want %s", status, got, want)
		}
	}
}

func TestPrunedJobIsNotRelaunched(t *testing.T) {
	f := good()
	f.jobStatus = ""
	j := jobRun(nil)
	meta.SetExternalName(j, "42")
	o, err := f.client(t).Observe(context.Background(), j)
	if err != nil || !o.ResourceExists || j.Status.AtProvider.Status != statusMissing {
		t.Fatalf("%+v %v %+v", o, err, j.Status.AtProvider)
	}
}

func TestUncertainLaunchBlocksRetry(t *testing.T) {
	for name, f := range map[string]*fakeAAP{
		"server error": {launchCode: 502, prompts: `{}`},
		"bad reply":    {launchCode: 201, launchBody: `<html>`, prompts: `{}`},
		"no id":        {launchCode: 201, launchBody: `{}`, prompts: `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, e, j := context.Background(), f.client(t), jobRun(map[string]string{"run": "2"})
			meta.SetExternalName(j, "41") // A re-run after an earlier job.
			if _, err := e.Create(ctx, j); !aap.IsUncertain(err) {
				t.Fatalf("want uncertain, got %v", err)
			}
			if _, err := e.Observe(ctx, j); err == nil {
				t.Fatal("Observe must stop the reconciler from launching again")
			}
			// Documented recovery: adopt the job, without launching.
			meta.RemoveAnnotations(j, AnnotationUncertain)
			meta.SetExternalName(j, "42")
			f.jobStatus = "successful"
			if o, err := e.Observe(ctx, j); err != nil || !o.ResourceExists || f.launches != 1 {
				t.Fatalf("adopt: %+v %v launches=%d", o, err, f.launches)
			}
		})
	}
}

func TestRejectedLaunchCanBeRetried(t *testing.T) {
	f := &fakeAAP{launchCode: 400, launchBody: `{"variables_needed_to_start":["x"]}`, prompts: `{}`}
	j := jobRun(nil)
	_, err := f.client(t).Create(context.Background(), j)
	if err == nil || aap.IsUncertain(err) || !strings.Contains(err.Error(), "variables_needed_to_start") {
		t.Fatalf("got %v", err)
	}
	if j.GetAnnotations()[AnnotationUncertain] != "" {
		t.Fatal("a rejected launch is not uncertain")
	}
}

func TestOverrideWithoutPromptIsRefused(t *testing.T) {
	f := good()
	j := jobRun(nil)
	j.Spec.ForProvider.Limit = ptr("web01")
	if _, err := f.client(t).Create(context.Background(), j); err == nil || !strings.Contains(err.Error(), "limit") || f.launches != 0 {
		t.Fatalf("err=%v launches=%d", err, f.launches)
	}
	f.prompts = `{"ask_limit_on_launch":true}`
	if _, err := f.client(t).Create(context.Background(), j); err != nil || f.lastBody != `{"limit":"web01"}` {
		t.Fatalf("err=%v body=%s", err, f.lastBody)
	}
}

func TestTemplateName(t *testing.T) {
	for name, ok := range map[string]bool{"one": true, "two": false, "none": false} {
		f, j := good(), jobRun(nil)
		j.Spec.ForProvider.JobTemplateID, j.Spec.ForProvider.JobTemplateName = nil, ptr(name)
		if _, err := f.client(t).Create(context.Background(), j); (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDelete(t *testing.T) {
	for _, tc := range []struct {
		cancel bool
		status string
		exists bool
	}{{false, "running", false}, {true, "running", true}, {true, "successful", false}, {true, "", false}} {
		f := good()
		f.jobStatus = tc.status
		e, j := f.client(t), jobRun(nil)
		meta.SetExternalName(j, "42")
		j.DeletionTimestamp = &metav1.Time{Time: time.Now()}
		j.Spec.ForProvider.CancelOnDelete = tc.cancel
		o, err := e.Observe(context.Background(), j)
		if err != nil || o.ResourceExists != tc.exists {
			t.Errorf("%+v: %+v %v", tc, o, err)
		}
	}
	f := good()
	j := jobRun(nil)
	meta.SetExternalName(j, "42")
	if _, err := f.client(t).Delete(context.Background(), j); err != nil || f.cancels != 1 {
		t.Errorf("cancel: %v %d", err, f.cancels)
	}
}

func TestCredentials(t *testing.T) {
	for raw, ok := range map[string]bool{
		`{"host":"https://aap.example.com","token":"t"}`:                   true,
		`{"host":"https://aap.example.com/","token":"t"}`:                  true,
		`{"host":"https://aap.example.com/api/controller","token":"t"}`:    false,
		`{"host":"https://aap.example.com","username":"a","password":"b"}`: false,
		`{"host":"aap.example.com","token":"t"}`:                           false,
		`nope`:                                                             false,
	} {
		if _, err := aap.New([]byte(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestExternalNameMustBeAJobID(t *testing.T) {
	j := jobRun(nil)
	meta.SetExternalName(j, "../users/1")
	if _, err := good().client(t).Observe(context.Background(), j); err == nil {
		t.Fatal("want an error")
	}
}
