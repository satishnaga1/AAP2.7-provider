// Package aap is a small client for the Ansible Automation Platform gateway.
package aap

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxBody = 4 << 20

// Credentials is the JSON document stored in the credentials Secret.
type Credentials struct {
	// Host is the platform gateway root, e.g. https://aap.example.com.
	Host string `json:"host"`
	// Token is an OAuth2 token issued by the platform gateway. AAP 2.7 does
	// not accept basic authentication.
	Token string `json:"token"`
	// CABundle is an optional PEM bundle used to verify the gateway.
	CABundle string `json:"ca_bundle,omitempty"`
	// InsecureSkipVerify disables TLS verification. Use only in a lab.
	InsecureSkipVerify bool `json:"insecure_skip_verify,omitempty"`
}

// StatusError is an unexpected HTTP response.
type StatusError struct {
	Method, Path string
	Code         int
	Body         string
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("AAP returned HTTP %d for %s %s", e.Code, e.Method, e.Path)
	switch {
	case e.Code == http.StatusUnauthorized:
		msg += " (AAP 2.7 needs a token issued by the platform gateway)"
	case e.Code >= 300 && e.Code < 400:
		msg += " (redirects are not followed; check the scheme and name in host)"
	}
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// IsNotFound reports whether err is an HTTP 404.
func IsNotFound(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Code == http.StatusNotFound
}

// UncertainError means a launch request may or may not have started a job.
type UncertainError struct{ Err error }

func (e *UncertainError) Error() string {
	return "cannot tell whether AAP launched the job: " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *UncertainError) Unwrap() error { return e.Err }

// IsUncertain reports whether err is an UncertainError.
func IsUncertain(err error) bool {
	var u *UncertainError
	return errors.As(err, &u)
}

// Client talks to the automation controller API through the gateway.
type Client struct {
	host  *url.URL
	token string
	http  *http.Client
	base  string // controller API path, e.g. /api/controller/v2/
}

// New parses JSON credentials and returns a client. It makes no requests.
func New(raw []byte) (*Client, error) {
	var c Credentials
	if err := json.Unmarshal(raw, &c); err != nil {
		// The decoder error could quote part of the secret, so drop it.
		return nil, errors.New("credentials are not valid JSON")
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.Host), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("credentials: host must be a URL such as https://aap.example.com")
	}
	if u.Path != "" || u.RawQuery != "" || u.User != nil {
		return nil, errors.New("credentials: host must be the gateway root, without a path, query or user")
	}
	token := strings.TrimSpace(c.Token)
	if token == "" {
		return nil, errors.New("credentials: token is required; AAP 2.7 does not accept a username and password")
	}
	t := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: c.InsecureSkipVerify} //nolint:gosec // Opt-in.
	if c.CABundle != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(c.CABundle)) {
			return nil, errors.New("credentials: ca_bundle holds no PEM certificate")
		}
		t.RootCAs = pool
	}
	return &Client{
		host:  u,
		token: token,
		http: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				TLSClientConfig:     t,
				TLSHandshakeTimeout: 10 * time.Second,
				DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			},
			// A redirect would turn the launch POST into a GET.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Close releases idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	u := *c.host
	u.Path, u.RawQuery = path, q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // Nothing to do about it.
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		text := strings.TrimSpace(string(b))
		if len(text) > 500 {
			text = text[:500] + "..."
		}
		return &StatusError{Method: method, Path: path, Code: resp.StatusCode, Body: text}
	}
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s %s did not return the expected JSON: %w", method, path, err)
	}
	return nil
}

// localPath returns the path of a discovered URL, refusing other hosts so that
// a misconfigured gateway is reported instead of silently worked around.
func (c *Client) localPath(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	if u.Host != "" && !strings.EqualFold(u.Host, c.host.Host) {
		return "", fmt.Errorf("AAP API discovery points at another host %q", u.Host)
	}
	if !strings.HasPrefix(u.Path, "/") {
		return "", fmt.Errorf("AAP API discovery returned an unusable path %q", s)
	}
	return strings.TrimRight(u.Path, "/") + "/", nil
}

// discover finds the controller API path through the gateway.
func (c *Client) discover(ctx context.Context) error {
	if c.base != "" {
		return nil
	}
	var root struct {
		APIs map[string]string `json:"apis"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/", nil, nil, &root); err != nil {
		return fmt.Errorf("cannot discover the AAP API: %w", err)
	}
	if root.APIs["controller"] == "" {
		return errors.New("GET /api/ lists no controller; host must be the platform gateway")
	}
	p, err := c.localPath(root.APIs["controller"])
	if err != nil {
		return err
	}
	var ver struct {
		Current string `json:"current_version"`
	}
	if err := c.do(ctx, http.MethodGet, p, nil, nil, &ver); err != nil {
		return fmt.Errorf("cannot discover the controller API version: %w", err)
	}
	base, err := c.localPath(ver.Current)
	if err != nil {
		return err
	}
	c.base = base
	return nil
}

// FindJobTemplate returns the ID of the only job template with this name.
func (c *Client) FindJobTemplate(ctx context.Context, name, organization string) (int64, error) {
	if err := c.discover(ctx); err != nil {
		return 0, err
	}
	q := url.Values{"name": {name}}
	if organization != "" {
		q.Set("organization__name", organization)
	}
	var list struct {
		Count   int `json:"count"`
		Results []struct {
			ID int64 `json:"id"`
		} `json:"results"`
	}
	if err := c.do(ctx, http.MethodGet, c.base+"job_templates/", q, nil, &list); err != nil {
		return 0, err
	}
	switch {
	case list.Count == 0 || len(list.Results) == 0:
		return 0, fmt.Errorf("no job template named %q is visible to this token", name)
	case list.Count > 1:
		return 0, fmt.Errorf("%d job templates are named %q; set organization or jobTemplateId", list.Count, name)
	}
	return list.Results[0].ID, nil
}

// LaunchRequest holds launch-time overrides. Unset fields are not sent.
type LaunchRequest struct {
	Inventory   *int64          `json:"inventory,omitempty"`
	Credentials []int64         `json:"credentials,omitempty"`
	Limit       *string         `json:"limit,omitempty"`
	JobType     *string         `json:"job_type,omitempty"`
	JobTags     *string         `json:"job_tags,omitempty"`
	SkipTags    *string         `json:"skip_tags,omitempty"`
	ExtraVars   json.RawMessage `json:"extra_vars,omitempty"`
}

// Launched is the result of a launch.
type Launched struct {
	// Ref identifies the job, e.g. "42" or "workflow_jobs/42" for a sliced job.
	Ref string
	// Ignored names the inputs AAP did not use.
	Ignored []string
}

type prompts struct {
	Inventory   bool `json:"ask_inventory_on_launch"`
	Credentials bool `json:"ask_credential_on_launch"`
	Limit       bool `json:"ask_limit_on_launch"`
	JobType     bool `json:"ask_job_type_on_launch"`
	JobTags     bool `json:"ask_tags_on_launch"`
	SkipTags    bool `json:"ask_skip_tags_on_launch"`
	Variables   bool `json:"ask_variables_on_launch"`
	Survey      bool `json:"survey_enabled"`
}

// blocked lists overrides the template would silently ignore. Ignoring a limit
// or a check-mode request would run the playbook where it was not wanted.
func (r LaunchRequest) blocked(p prompts) []string {
	var out []string
	add := func(set, allowed bool, name string) {
		if set && !allowed {
			out = append(out, name)
		}
	}
	add(r.Inventory != nil, p.Inventory, "inventoryId")
	add(len(r.Credentials) > 0, p.Credentials, "credentialIds")
	add(r.Limit != nil, p.Limit, "limit")
	add(r.JobType != nil, p.JobType, "jobType")
	add(r.JobTags != nil, p.JobTags, "jobTags")
	add(r.SkipTags != nil, p.SkipTags, "skipTags")
	add(len(r.ExtraVars) > 0, p.Variables || p.Survey, "extraVars")
	return out
}

// Launch starts a job from a template. An UncertainError must not be retried
// blindly, since a job may already be running.
func (c *Client) Launch(ctx context.Context, template int64, r LaunchRequest) (Launched, error) {
	if err := c.discover(ctx); err != nil {
		return Launched{}, err
	}
	path := fmt.Sprintf("%sjob_templates/%d/launch/", c.base, template)
	var p prompts
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &p); err != nil {
		return Launched{}, err
	}
	if b := r.blocked(p); len(b) > 0 {
		return Launched{}, fmt.Errorf("job template %d does not allow %s to be set at launch; enable \"Prompt on launch\" for it in AAP",
			template, strings.Join(b, ", "))
	}

	var res struct {
		ID      int64                      `json:"id"`
		Type    string                     `json:"type"`
		Ignored map[string]json.RawMessage `json:"ignored_fields"`
	}
	if err := c.do(ctx, http.MethodPost, path, nil, r, &res); err != nil {
		var s *StatusError
		var op *net.OpError
		rejected := errors.As(err, &s) && s.Code < 500
		notSent := errors.As(err, &op) && op.Op == "dial"
		if rejected || notSent {
			return Launched{}, err
		}
		return Launched{}, &UncertainError{Err: err}
	}
	if res.ID == 0 {
		return Launched{}, &UncertainError{Err: errors.New("the response holds no job ID")}
	}
	l := Launched{Ref: strconv.FormatInt(res.ID, 10)}
	if res.Type == "workflow_job" {
		l.Ref = "workflow_jobs/" + l.Ref
	}
	for k, v := range res.Ignored {
		// Report names only: the values may be sensitive.
		var nested map[string]json.RawMessage
		if json.Unmarshal(v, &nested) == nil && len(nested) > 0 {
			for n := range nested {
				l.Ignored = append(l.Ignored, k+"."+n)
			}
			continue
		}
		l.Ignored = append(l.Ignored, k)
	}
	sort.Strings(l.Ignored)
	return l, nil
}

// Job is the state of a job.
type Job struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Explanation string `json:"job_explanation"`
	Started     string `json:"started"`
	Finished    string `json:"finished"`
}

// Active reports whether a job status means the job has not finished.
func Active(status string) bool {
	switch status {
	case "new", "pending", "waiting", "running":
		return true
	}
	return false
}

func (c *Client) jobPath(ref string) (string, error) {
	kind, id := "jobs", ref
	if s, ok := strings.CutPrefix(ref, "workflow_jobs/"); ok {
		kind, id = "workflow_jobs", s
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return "", fmt.Errorf("external name %q is not an AAP job ID", ref)
	}
	return fmt.Sprintf("%s%s/%d/", c.base, kind, n), nil
}

// GetJob returns a job.
func (c *Client) GetJob(ctx context.Context, ref string) (Job, error) {
	var j Job
	if err := c.discover(ctx); err != nil {
		// Not %w: a 404 here must not look like a missing job.
		return j, errors.New(err.Error())
	}
	p, err := c.jobPath(ref)
	if err != nil {
		return j, err
	}
	err = c.do(ctx, http.MethodGet, p, nil, nil, &j)
	return j, err
}

// CancelJob asks AAP to cancel a job. A finished job is not an error.
func (c *Client) CancelJob(ctx context.Context, ref string) error {
	if err := c.discover(ctx); err != nil {
		return err
	}
	p, err := c.jobPath(ref)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodPost, p+"cancel/", nil, struct{}{}, nil)
	var s *StatusError
	if errors.As(err, &s) && s.Code == http.StatusMethodNotAllowed {
		return nil
	}
	return err
}
