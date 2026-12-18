// Package server imitates the AAP endpoints the provider uses, so that it can
// be tested without an AAP subscription. It is not AAP.
//
// Templates that exist from the start: job templates 7 "hello-world" accepts
// every prompt, 8 "no-prompts" accepts none, 9 "always-fails" ends as failed,
// 10 "lost-reply" launches but answers 502, 11 "long-running" runs until
// cancelled; workflow job template 20 "hello-workflow".
package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Token is the only token the server accepts.
const Token = "mock-token"

const (
	v2 = "/api/controller/v2/"
	gw = "/api/gateway/v1/"
)

type object map[string]any

// Server is an in-memory AAP.
type Server struct {
	// Step is how long a job or sync stays in each state.
	Step time.Duration

	mu      sync.Mutex
	next    int
	objects map[string]map[int]object // By collection, then ID.
	started map[string]time.Time
	log     []string
}

// New returns a server with the initial objects.
func New(step time.Duration) *Server {
	s := &Server{Step: step, next: 100, objects: map[string]map[int]object{}, started: map[string]time.Time{}}
	put := func(c string, id int, o object) {
		if s.objects[c] == nil {
			s.objects[c] = map[int]object{}
		}
		o["id"] = id
		s.objects[c][id] = o
	}
	put("organizations", 1, object{"name": "Default"})
	put("credential_types", 1, object{"name": "Machine"})
	put("credential_types", 2, object{"name": "Source Control"})
	for id, name := range map[int]string{7: "hello-world", 8: "no-prompts", 9: "always-fails", 10: "lost-reply", 11: "long-running"} {
		o := object{"name": name}
		for _, k := range []string{"inventory", "credential", "limit", "job_type", "tags", "skip_tags", "variables"} {
			o["ask_"+k+"_on_launch"] = id != 8
		}
		put("job_templates", id, o)
	}
	put("workflow_job_templates", 20, object{"name": "hello-workflow", "ask_variables_on_launch": true})
	return s
}

// Log returns a line for every request that changed something.
func (s *Server) Log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.log)
}

// Edit changes an object behind the provider's back.
func (s *Server) Edit(collection string, id int, f func(map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.objects[collection][id])
}

// Get returns a copy of an object, or nil.
func (s *Server) Get(collection string, id int) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.objects[collection][id]; o != nil {
		return s.view(collection, o)
	}
	return nil
}

func (s *Server) logf(format string, a ...any) {
	l := fmt.Sprintf(format, a...)
	s.log = append(s.log, l)
	log.Print(l)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if v != nil {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			log.Print(err)
		}
	}
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"detail": msg})
}

// ServeHTTP serves the API.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+Token {
		fail(w, http.StatusUnauthorized, "Authentication credentials were not provided.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body := object{}
	if r.Method == http.MethodPost || r.Method == http.MethodPatch {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	p := r.URL.Path
	switch {
	case p == "/api/":
		reply(w, 200, map[string]any{"apis": map[string]string{"gateway": "/api/gateway/", "controller": "/api/controller/"}})
	case p == "/api/controller/":
		reply(w, 200, map[string]string{"current_version": v2})
	case strings.HasPrefix(p, gw+"organizations/"):
		s.route(w, r, strings.TrimPrefix(p, gw), body)
	case strings.HasPrefix(p, v2):
		if strings.HasPrefix(p, v2+"organizations/") && r.Method != http.MethodGet {
			fail(w, http.StatusForbidden, "Organizations are managed by the platform gateway.")
			return
		}
		s.route(w, r, strings.TrimPrefix(p, v2), body)
	default:
		fail(w, http.StatusNotFound, "Not found.")
	}
}

func (s *Server) route(w http.ResponseWriter, r *http.Request, path string, body object) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	c := parts[0]
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			s.list(w, r, c, func(o object) bool { return s.matches(c, o, r) })
		case http.MethodPost:
			s.create(w, c, body)
		default:
			fail(w, http.StatusMethodNotAllowed, "no")
		}
		return
	}
	id, _ := strconv.Atoi(parts[1]) //nolint:errcheck // Zero does not exist.
	o := s.objects[c][id]
	if o == nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if len(parts) == 3 {
		s.sub(w, r, c, id, o, parts[2], body)
		return
	}
	switch r.Method {
	case http.MethodGet:
		reply(w, 200, s.view(c, o))
	case http.MethodPatch:
		for k, v := range body {
			o[k] = v
		}
		s.logf("PATCH %s/%d %v", c, id, keys(body))
		reply(w, 200, s.view(c, o))
	case http.MethodDelete:
		delete(s.objects[c], id)
		if c == "workflow_job_template_nodes" {
			for _, n := range s.objects[c] {
				for _, e := range []string{"success_nodes", "failure_nodes", "always_nodes"} {
					n[e] = without(ids(n[e]), id)
				}
			}
		}
		s.logf("DELETE %s/%d", c, id)
		reply(w, http.StatusNoContent, nil)
	default:
		fail(w, http.StatusMethodNotAllowed, "no")
	}
}

func (s *Server) sub(w http.ResponseWriter, r *http.Request, c string, id int, o object, sub string, body object) {
	switch {
	case sub == "launch":
		s.launch(w, r, c, id, o, body)
	case sub == "cancel":
		if st := s.view(c, o)["status"]; st != "pending" && st != "running" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		o["canceled"] = true
		s.logf("CANCELED job=%d", id)
		reply(w, http.StatusAccepted, nil)
	case sub == "workflow_nodes" && r.Method == http.MethodPost:
		body["workflow_job_template"] = float64(id)
		for _, e := range []string{"success_nodes", "failure_nodes", "always_nodes"} {
			body[e] = []int{}
		}
		s.create(w, "workflow_job_template_nodes", body)
	case sub == "workflow_nodes":
		s.list(w, r, "workflow_job_template_nodes", func(n object) bool { return n["workflow_job_template"] == float64(id) })
	case r.Method == http.MethodGet:
		target := map[string]string{"children": "groups"}[sub]
		if target == "" {
			target = sub
		}
		have := ids(o["_"+sub])
		s.list(w, r, target, func(x object) bool { return slices.Contains(have, x["id"].(int)) })
	default: // Associate or disassociate.
		f, n := "_"+sub, int(body["id"].(float64))
		if strings.HasSuffix(sub, "_nodes") {
			f = sub
		}
		o[f] = without(ids(o[f]), n)
		verb := "UNLINK"
		if body["disassociate"] != true {
			o[f], verb = append(ids(o[f]), n), "LINK"
		}
		s.logf("%s %s/%d/%s %d", verb, c, id, sub, n)
		reply(w, http.StatusNoContent, nil)
	}
}

func (s *Server) launch(w http.ResponseWriter, r *http.Request, c string, id int, o, body object) {
	if r.Method == http.MethodGet {
		out := object{"survey_enabled": false}
		for k, v := range o {
			if strings.HasPrefix(k, "ask_") {
				out[k] = v
			}
		}
		reply(w, 200, out)
		return
	}
	jobs, typ := "jobs", "job"
	if c == "workflow_job_templates" {
		jobs, typ = "workflow_jobs", "workflow_job"
	}
	s.next++
	n := s.next
	if s.objects[jobs] == nil {
		s.objects[jobs] = map[int]object{}
	}
	s.objects[jobs][n] = object{"id": n, "type": typ, "name": o["name"], "template": id, "job_explanation": ""}
	s.started[fmt.Sprint(jobs, n)] = time.Now()
	s.logf("LAUNCHED job=%d template=%d request=%v", n, id, map[string]any(body))
	if id == 10 {
		fail(w, http.StatusBadGateway, "upstream reply lost")
		return
	}
	reply(w, http.StatusCreated, object{typ: n, "id": n, "type": typ, "ignored_fields": object{}})
}

func (s *Server) create(w http.ResponseWriter, c string, body object) {
	for _, o := range s.objects[c] {
		if c != "workflow_job_template_nodes" && o["name"] == body["name"] &&
			fmt.Sprint(o["organization"]) == fmt.Sprint(body["organization"]) && fmt.Sprint(o["inventory"]) == fmt.Sprint(body["inventory"]) {
			reply(w, http.StatusBadRequest, object{"__all__": []string{"An object with this name already exists."}})
			return
		}
	}
	if c == "job_templates" {
		p, _ := body["project"].(float64) //nolint:errcheck // Zero does not exist.
		if o := s.objects["projects"][int(p)]; o == nil || s.view("projects", o)["status"] != "successful" {
			reply(w, http.StatusBadRequest, object{"playbook": []string{"Playbook not found for project."}})
			return
		}
	}
	s.next++
	body["id"] = s.next
	if s.objects[c] == nil {
		s.objects[c] = map[int]object{}
	}
	s.objects[c][s.next] = body
	s.started[fmt.Sprint(c, s.next)] = time.Now()
	s.logf("CREATE %s/%d %v", c, s.next, body["name"])
	reply(w, http.StatusCreated, s.view(c, body))
}

// view adds what AAP computes and hides secrets.
func (s *Server) view(c string, o object) object {
	out := object{}
	for k, v := range o {
		if !strings.HasPrefix(k, "_") {
			out[k] = v
		}
	}
	id, _ := o["id"].(int) //nolint:errcheck // Always set.
	if c == "jobs" || c == "workflow_jobs" || c == "projects" {
		out["status"] = s.status(c, id, o)
	}
	if in, ok := o["inputs"].(map[string]any); ok {
		shown := object{}
		for k, v := range in {
			if k == "password" || k == "ssh_key_data" {
				v = "$encrypted$"
			}
			shown[k] = v
		}
		out["inputs"] = shown
	}
	return out
}

func (s *Server) status(c string, id int, o object) string {
	age := time.Since(s.started[fmt.Sprint(c, id)])
	switch {
	case o["canceled"] == true:
		return "canceled"
	case age < s.Step:
		return "pending"
	case age < 2*s.Step || (c == "jobs" && o["template"] == 11):
		return "running"
	case c == "jobs" && o["template"] == 9:
		return "failed"
	}
	return "successful"
}

func (s *Server) matches(c string, o object, r *http.Request) bool {
	q := r.URL.Query()
	if n := q.Get("name"); n != "" && o["name"] != n {
		return false
	}
	if n := q.Get("inventory"); n != "" && fmt.Sprint(o["inventory"]) != n {
		return false
	}
	if n := q.Get("organization__name"); n != "" {
		org := o["organization"]
		if c == "job_templates" { // AAP takes it from the project.
			p, _ := o["project"].(float64) //nolint:errcheck // Zero does not exist.
			org = s.objects["projects"][int(p)]["organization"]
		}
		i, _ := org.(float64) //nolint:errcheck // Zero does not exist.
		return s.objects["organizations"][int(i)]["name"] == n
	}
	return true
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, c string, keep func(object) bool) {
	all := []object{}
	for _, o := range s.objects[c] {
		if keep(o) {
			all = append(all, s.view(c, o))
		}
	}
	slices.SortFunc(all, func(a, b object) int { return a["id"].(int) - b["id"].(int) })
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size")) //nolint:errcheck // Default below.
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))      //nolint:errcheck // Default below.
	// Small pages, so that tests notice missing pagination.
	size, page = min(max(size, 1), 2), max(page, 1)
	from, to := min((page-1)*size, len(all)), min(page*size, len(all))
	var next any
	if to < len(all) {
		next = fmt.Sprintf("%s?page=%d", r.URL.Path, page+1)
	}
	reply(w, 200, object{"count": len(all), "next": next, "results": all[from:to]})
}

func ids(v any) []int {
	l, _ := v.([]int) //nolint:errcheck // Nil is fine.
	return l
}

func without(l []int, id int) []int {
	return slices.DeleteFunc(slices.Clone(l), func(x int) bool { return x == id })
}

func keys(o object) []string {
	out := []string{}
	for k := range o {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
