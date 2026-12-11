package nibfinapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// This file is the Worker's routes that run the GitHub and Worker parts of
// init for one repository (nibfin-core src/worker/README.md, "Init"). A
// request that cannot finish in one call answers partial; calling it again
// with the discovery it returned continues.

// States of the init answers.
const (
	InitPlanned   = "planned"
	InitApplied   = "applied"
	InitConfirmed = "confirmed"
	InitPartial   = "partial"
)

// InitStep is one item of init's plan.
type InitStep struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Detail   string `json:"detail"`
	Current  string `json:"current"`
	Next     string `json:"next"`
	NoChange bool   `json:"noChange"`
}

// InitPlanAnswer is what init would change. Hash is set once State is
// planned and names what the user confirms.
type InitPlanAnswer struct {
	State     string     `json:"state"`
	Admin     bool       `json:"admin"`
	Steps     []InitStep `json:"steps"`
	Notes     []string   `json:"notes"`
	Hash      string     `json:"hash"`
	Discovery string     `json:"discovery"`
}

// InitApplyAnswer lists the steps that still changed something when the call
// planned again, each with whether the Worker wrote it.
type InitApplyAnswer struct {
	State string `json:"state"`
	Steps []struct {
		ID   string `json:"id"`
		Done bool   `json:"done"`
	} `json:"steps"`
	Discovery string `json:"discovery"`
}

// InitCheck is one step as read back.
type InitCheck struct {
	ID        string `json:"id"`
	Confirmed bool   `json:"confirmed"`
	State     string `json:"state"`
	Problem   string `json:"problem"`
}

// InitReadBackAnswer is what holds of init. Fields is the whole answer, for
// the repository's facts the result passes on.
type InitReadBackAnswer struct {
	State     string
	Steps     []InitCheck
	Notes     []string
	Discovery string
	Fields    map[string]json.RawMessage
}

// initPath is the init route step of owner/name in the installation.
func initPath(id int64, owner, name, step string) string {
	return under(id, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/init/"+step)
}

// initBody is the body of an init request; hash is only apply's.
func initBody(hash, discovery string) map[string]string {
	body := map[string]string{}
	if hash != "" {
		body["hash"] = hash
	}
	if discovery != "" {
		body["discovery"] = discovery
	}
	return body
}

// InitPlan reads what init of owner/name would change; it writes nothing.
func InitPlan(ctx context.Context, token string, id int64, owner, name, discovery string) (InitPlanAnswer, error) {
	path := initPath(id, owner, name, "plan")
	var r InitPlanAnswer
	if err := Send(ctx, http.MethodPost, path, token, initBody("", discovery), &r); err != nil {
		return InitPlanAnswer{}, err
	}
	switch {
	case r.State == InitPartial:
	case r.State != InitPlanned:
		return InitPlanAnswer{}, badAnswer(path, "it is neither a plan nor part of one")
	case r.Hash == "" || len(r.Steps) == 0:
		return InitPlanAnswer{}, badAnswer(path, "the plan has no hash or no step")
	}
	for _, s := range r.Steps {
		if s.ID == "" {
			return InitPlanAnswer{}, badAnswer(path, "a step has no id")
		}
	}
	return r, nil
}

// InitApply writes the changes of the plan hash names, as far as one call
// reaches.
func InitApply(ctx context.Context, token string, id int64, owner, name, hash, discovery string) (InitApplyAnswer, error) {
	path := initPath(id, owner, name, "apply")
	var r InitApplyAnswer
	if err := Send(ctx, http.MethodPost, path, token, initBody(hash, discovery), &r); err != nil {
		return InitApplyAnswer{}, err
	}
	if r.State != InitApplied && r.State != InitPartial {
		return InitApplyAnswer{}, badAnswer(path, "it does not say whether init was applied")
	}
	return r, nil
}

// InitReadBack reads what holds of init. A read-back that finds a difference
// is the Worker's refusal NOT_APPLIED, which carries the same fields; it is
// returned as an answer too, with State not confirmed.
func InitReadBack(ctx context.Context, token string, id int64, owner, name, discovery string) (InitReadBackAnswer, error) {
	path := initPath(id, owner, name, "readback")
	var fields map[string]json.RawMessage
	err := Send(ctx, http.MethodPost, path, token, initBody("", discovery), &fields)
	different := false
	if f := FailureOf(err); f != nil && f.Code == "NOT_APPLIED" && f.Details["steps"] != nil {
		fields, different, err = f.Details, true, nil
	}
	if err != nil {
		return InitReadBackAnswer{}, err
	}
	r := InitReadBackAnswer{Fields: fields}
	for key, into := range map[string]any{"state": &r.State, "steps": &r.Steps, "notes": &r.Notes, "discovery": &r.Discovery} {
		if raw, ok := fields[key]; ok && json.Unmarshal(raw, into) != nil {
			return InitReadBackAnswer{}, badAnswer(path, "its "+key+" is not as expected")
		}
	}
	if different {
		r.State = "different"
	} else if r.State != InitConfirmed && r.State != InitPartial {
		return InitReadBackAnswer{}, badAnswer(path, "it does not say whether init is confirmed")
	}
	return r, nil
}
