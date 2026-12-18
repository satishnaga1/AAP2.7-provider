package controller

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/rajesh144254/provider-aap/apis/v1alpha1"
	"github.com/rajesh144254/provider-aap/internal/aap"
)

// edges are the links between workflow steps.
var edges = []string{"success_nodes", "failure_nodes", "always_nodes"}

const nodeCollection = "workflow_job_template_nodes/"

// nodePlan is what must change in the steps of a workflow.
type nodePlan struct {
	ids    map[string]int64 // Steps that stay, by identifier.
	create []map[string]any
	patch  map[int64]map[string]any
	remove []int64
	add    []edge
	drop   []edge
}

type edge struct{ from, kind, to string }

func (p *nodePlan) empty() bool {
	return len(p.create)+len(p.patch)+len(p.remove)+len(p.add)+len(p.drop) == 0
}

// planNodes returns nil when the steps are up to date.
func (c *objectClient[T]) planNodes(ctx context.Context, id string, want []v1alpha1.WorkflowNode, org string) (*nodePlan, error) {
	items, err := c.aap.List(ctx, c.path(id)+"workflow_nodes/")
	if err != nil {
		return nil, err
	}
	have, names := map[string]map[string]any{}, map[int64]string{}
	for _, i := range items {
		n := fmt.Sprint(i["identifier"])
		have[n], names[aap.ID(i["id"])] = i, n
	}

	p := &nodePlan{ids: map[string]int64{}, patch: map[int64]map[string]any{}}
	wantNames, wantEdges := map[string]bool{}, []edge{}
	for _, n := range want {
		if wantNames[n.Identifier] {
			return nil, fmt.Errorf("nodes: identifier %q is used twice", n.Identifier)
		}
		wantNames[n.Identifier] = true
	}
	for _, n := range want {
		for i, targets := range [][]string{n.SuccessNodes, n.FailureNodes, n.AlwaysNodes} {
			for _, t := range targets {
				if !wantNames[t] {
					return nil, fmt.Errorf("nodes: %q refers to %q, which is not a node", n.Identifier, t)
				}
				wantEdges = append(wantEdges, edge{n.Identifier, edges[i], t})
			}
		}
		body, err := toBody(n)
		if err != nil {
			return nil, err
		}
		for _, e := range edges {
			delete(body, e)
		}
		if err := c.resolveUnified(ctx, body, org); err != nil {
			return nil, fmt.Errorf("node %q: %w", n.Identifier, err)
		}
		if err := c.resolveRefs(ctx, body, map[string]string{"inventory": "inventories"}, org); err != nil {
			return nil, fmt.Errorf("node %q: %w", n.Identifier, err)
		}
		got := have[n.Identifier]
		if got == nil {
			p.create = append(p.create, body)
			continue
		}
		nodeID := aap.ID(got["id"])
		p.ids[n.Identifier] = nodeID
		for f, w := range body {
			if !equal(w, got[f]) {
				if p.patch[nodeID] == nil {
					p.patch[nodeID] = map[string]any{}
				}
				p.patch[nodeID][f] = w
			}
		}
	}

	haveEdges := []edge{}
	for name, got := range have {
		if !wantNames[name] {
			p.remove = append(p.remove, aap.ID(got["id"]))
			continue
		}
		for _, k := range edges {
			targets, _ := got[k].([]any) //nolint:errcheck // Nil is fine.
			for _, t := range targets {
				haveEdges = append(haveEdges, edge{name, k, names[aap.ID(t)]})
			}
		}
	}
	for _, e := range wantEdges {
		if !slices.Contains(haveEdges, e) && !slices.Contains(p.add, e) {
			p.add = append(p.add, e)
		}
	}
	for _, e := range haveEdges {
		// Links to a removed step disappear with it.
		if !slices.Contains(wantEdges, e) && wantNames[e.to] {
			p.drop = append(p.drop, e)
		}
	}
	if p.empty() {
		return nil, nil //nolint:nilnil // Documented above.
	}
	return p, nil
}

// applyNodes removes before it adds, so that moving a link cannot briefly form
// a cycle, which AAP rejects.
func (c *objectClient[T]) applyNodes(ctx context.Context, base string, p *nodePlan) error {
	for _, id := range p.remove {
		if err := c.call(ctx, http.MethodDelete, fmt.Sprintf("%s%d/", nodeCollection, id), nil, nil, nil); err != nil && !aap.IsNotFound(err) {
			return err
		}
	}
	for id, patch := range p.patch {
		if err := c.call(ctx, http.MethodPatch, fmt.Sprintf("%s%d/", nodeCollection, id), nil, patch, nil); err != nil {
			return err
		}
	}
	for _, body := range p.create {
		var res struct {
			ID int64 `json:"id"`
		}
		if err := c.call(ctx, http.MethodPost, base+"workflow_nodes/", nil, body, &res); err != nil {
			return fmt.Errorf("node %q: %w", body["identifier"], err)
		}
		p.ids[fmt.Sprint(body["identifier"])] = res.ID
	}
	for _, e := range p.drop {
		if err := c.link(ctx, p.path(e), nil, []int64{p.ids[e.to]}); err != nil {
			return err
		}
	}
	for _, e := range p.add {
		if err := c.link(ctx, p.path(e), []int64{p.ids[e.to]}, nil); err != nil {
			return fmt.Errorf("link from %q to %q: %w", e.from, e.to, err)
		}
	}
	return nil
}

func (p *nodePlan) path(e edge) string {
	return fmt.Sprintf("%s%d/%s/", nodeCollection, p.ids[e.from], e.kind)
}
