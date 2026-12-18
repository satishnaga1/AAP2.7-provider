// Command mockaap imitates the few AAP gateway endpoints the provider uses, so
// the provider can be tested without an AAP subscription. It is not AAP.
//
// Templates: 7 "hello-world" accepts every prompt, 8 "no-prompts" accepts none,
// 9 "always-fails" ends as failed, 10 "lost-reply" launches but answers 502,
// 11 "long-running" runs until cancelled.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const token = "mock-token"

type job struct {
	template int
	started  time.Time
	canceled bool
	request  map[string]any
}

type server struct {
	mu   sync.Mutex
	jobs []*job
}

var templates = map[int]string{7: "hello-world", 8: "no-prompts", 9: "always-fails", 10: "lost-reply", 11: "long-running"}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print(err)
	}
}

func (j *job) status() string {
	age := time.Since(j.started)
	switch {
	case j.canceled:
		return "canceled"
	case age < 2*time.Second:
		return "pending"
	case age < 5*time.Second || j.template == 11:
		return "running"
	case j.template == 9:
		return "failed"
	}
	return "successful"
}

func (s *server) launch(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id")) //nolint:errcheck // Zero is not a template.
	if templates[id] == "" {
		reply(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	if r.Method == http.MethodGet {
		out := map[string]any{"can_start_without_user_input": true, "survey_enabled": false}
		for _, k := range []string{"inventory", "credential", "limit", "job_type", "tags", "skip_tags", "variables"} {
			out["ask_"+k+"_on_launch"] = id != 8
		}
		reply(w, http.StatusOK, out)
		return
	}
	j := &job{template: id, started: time.Now()}
	if err := json.NewDecoder(r.Body).Decode(&j.request); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
		return
	}
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	n := len(s.jobs)
	s.mu.Unlock()
	log.Printf("LAUNCHED job=%d template=%d request=%v", n, id, j.request)
	if id == 10 {
		reply(w, http.StatusBadGateway, map[string]string{"detail": "upstream reply lost"})
		return
	}
	reply(w, http.StatusCreated, map[string]any{"job": n, "id": n, "type": "job", "ignored_fields": map[string]any{}})
}

func (s *server) find(r *http.Request) (int, *job) {
	id, _ := strconv.Atoi(r.PathValue("id")) //nolint:errcheck // Zero is not a job.
	if id < 1 || id > len(s.jobs) {
		return 0, nil
	}
	return id, s.jobs[id-1]
}

func (s *server) get(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, j := s.find(r)
	if j == nil {
		reply(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	reply(w, http.StatusOK, map[string]any{
		"id": id, "type": "job", "name": templates[j.template], "status": j.status(),
		"started": j.started.UTC().Format(time.RFC3339), "finished": nil, "job_explanation": "",
	})
}

func (s *server) cancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, j := s.find(r)
	if j == nil || (j.status() != "pending" && j.status() != "running") {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	j.canceled = true
	log.Printf("CANCELED job=%d", id)
	w.WriteHeader(http.StatusAccepted)
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	results := []map[string]any{}
	for id, name := range templates {
		if name == r.URL.Query().Get("name") {
			results = append(results, map[string]any{"id": id, "name": name})
		}
	}
	reply(w, http.StatusOK, map[string]any{"count": len(results), "results": results})
}

func main() {
	s, mux := &server{}, http.NewServeMux()
	const v2 = "/api/controller/v2/"
	mux.HandleFunc("GET /api/{$}", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{"apis": map[string]string{"gateway": "/api/gateway/", "controller": "/api/controller/"}})
	})
	mux.HandleFunc("GET /api/controller/{$}", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]string{"current_version": v2})
	})
	mux.HandleFunc("GET "+v2+"job_templates/{$}", s.list)
	mux.HandleFunc("GET "+v2+"job_templates/{id}/launch/", s.launch)
	mux.HandleFunc("POST "+v2+"job_templates/{id}/launch/", s.launch)
	mux.HandleFunc("GET "+v2+"jobs/{id}/", s.get)
	mux.HandleFunc("POST "+v2+"jobs/{id}/cancel/", s.cancel)

	auth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			reply(w, http.StatusUnauthorized, map[string]string{"detail": "Authentication credentials were not provided."})
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: ":8080", Handler: auth, ReadHeaderTimeout: 5 * time.Second}
	fmt.Println("mock AAP listening on :8080")
	log.Fatal(srv.ListenAndServe())
}
