package nibfinapp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is the Worker's /exclusion routes: the repair state of a pending
// Issue and the answer to the options of its repair record (nibfin-core
// src/worker/README.md, "Exclusion"). Both take only an App user token, which
// they use with the user's own GitHub rights.

const exclusionPath = "/exclusion"

// ExclusionRead reads the exclusion state of the Issue of repo (OWNER/REPO).
func ExclusionRead(ctx context.Context, token, repo string, issue int) (op.Exclusion, error) {
	path := exclusionPath + "?repo=" + url.QueryEscape(repo) + "&issue=" + strconv.Itoa(issue)
	var r op.Exclusion
	if err := Send(ctx, http.MethodGet, path, token, nil, &r); err != nil {
		return op.Exclusion{}, err
	}
	switch {
	case r.URL == "" || r.You.Login == "":
		return op.Exclusion{}, badAnswer(path, "it has no Issue or no user")
	case !r.Pending:
	case r.State != op.ExclusionRepairing && r.State != op.ExclusionWaitingForChoice && r.State != op.ExclusionNeedsPerson:
		return op.Exclusion{}, badAnswer(path, "its state is not one gh nibfin knows")
	case r.State == op.ExclusionWaitingForChoice && (r.Record == nil || len(r.Options) == 0):
		return op.Exclusion{}, badAnswer(path, "it waits for a choice without a record or options")
	}
	return r, nil
}

// ExclusionAnswer answers a record. It is sent once: the Worker retries
// GitHub itself, and sending again after a lost answer would find the Issue
// no longer pending and report a success as a refusal.
func ExclusionAnswer(ctx context.Context, token string, reply op.ExclusionReply) (op.ExclusionAnswered, error) {
	var r op.ExclusionAnswered
	if err := Send(ghretry.Once(ctx), http.MethodPost, exclusionPath, token, reply, &r); err != nil {
		return op.ExclusionAnswered{}, err
	}
	if r.ReadBack == nil {
		return op.ExclusionAnswered{}, badAnswer(exclusionPath, "it has no read-back")
	}
	return r, nil
}
