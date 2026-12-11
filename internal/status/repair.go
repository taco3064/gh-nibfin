package status

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/repair"
)

// States of a pending Issue, as status reports them.
const (
	// stateRepairing is a record that covers the stop and is still working
	// on it.
	stateRepairing = "repairing"
	// stateChoose is a record with numbered options a person chooses from.
	stateChoose = "choose"
	// stateAct is everything else: a record with follow-up advice, or no
	// record that covers the stop.
	stateAct = "act"
)

// Repair is the repair state of a pending Issue, as the Nibfin Worker reads
// it from the repair record Core's repair stage writes (Proposal R4.49,
// R9.52).
type Repair struct {
	// State is repairing (the stage is retrying, waiting, running the
	// repair agent, rerunning CI or amending the Issue), choose (Options
	// wait for a person's choice) or act (a person follows the advice, or
	// no record covers the stop).
	State string `json:"state"`
	// Reason is one line: the record's, or why there is none.
	Reason   string `json:"reason"`
	Category string `json:"category,omitempty"`
	// Done is what the stage did.
	Done   string `json:"done,omitempty"`
	Advice string `json:"advice,omitempty"`
	// Options are set only for choose: 2–4 of them, one Recommended.
	// resume --option N answers them.
	Options []RepairOption `json:"options,omitempty"`
	// Steps and BugReport are the record's follow-up advice.
	Steps     []RepairStep     `json:"steps,omitempty"`
	BugReport *RepairBugReport `json:"bugReport,omitempty"`
	// Record links the repair record comment; empty when no record covers
	// the stop.
	Record string `json:"record,omitempty"`
	// Job is the id of the nibfin-host job the pending comment (or, when it
	// names none, the repair record) names as its run record (Proposal
	// R4.59); empty when no job is named.
	Job string `json:"job,omitempty"`
	// CanAnswer is whether the current gh user has the write permission an
	// answer needs (R9.56).
	CanAnswer *bool `json:"canAnswer,omitempty"`
}

// RepairOption is one numbered option of a choose record.
type RepairOption struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Consequence string `json:"consequence"`
	// IssueChange is how the Issue changes when this option is chosen.
	IssueChange string `json:"issueChange"`
	Recommended bool   `json:"recommended"`
}

// RepairStep is one follow-up step, with a link or a command to run.
type RepairStep struct {
	Text    string `json:"text"`
	Link    string `json:"link,omitempty"`
	Command string `json:"command,omitempty"`
}

// RepairBugReport is what to file at Nibfin for a Nibfin process error.
type RepairBugReport struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// toRepair is the Worker's exclusion state of a pending Issue in status's
// names.
func toRepair(e op.Exclusion) *Repair {
	state := stateAct
	switch e.State {
	case op.ExclusionRepairing:
		state = stateRepairing
	case op.ExclusionWaitingForChoice:
		state = stateChoose
	}
	canAnswer := e.You.CanAnswer
	out := &Repair{State: state, Reason: e.Reason, Category: e.Category, Done: e.Done, Advice: e.Advice, CanAnswer: &canAnswer}
	if e.Record != nil {
		out.Record = e.Record.URL
	}
	for _, o := range e.Options {
		out.Options = append(out.Options, RepairOption(o))
	}
	for _, s := range e.Steps {
		out.Steps = append(out.Steps, RepairStep(s))
	}
	if b := e.BugReport; b != nil {
		out.BugReport = &RepairBugReport{URL: b.URL, Title: b.Title, Body: b.Body}
	}
	return out
}

// commentLink is the id at the end of an Issue comment's link.
var commentLink = regexp.MustCompile(`#issuecomment-([1-9][0-9]*)$`)

// runJob is the job id of the `Run: job <id>` line of the comment that
// explains the stop, or of the repair record when that names none (Proposal
// R4.59). The Worker returns neither body, so the gh login reads them; a
// failed read names no job.
func (r *reader) runJob(ctx context.Context, repo string, e op.Exclusion) string {
	var ids []string
	if e.Cause != nil {
		if m := commentLink.FindStringSubmatch(e.Cause.URL); m != nil {
			ids = append(ids, m[1])
		}
	}
	if e.Record != nil && e.Record.ID > 0 {
		ids = append(ids, strconv.FormatInt(e.Record.ID, 10))
	}
	for _, id := range ids {
		var c struct {
			Body string `json:"body"`
		}
		if r.get(ctx, base(repo)+"/issues/comments/"+id, &c) != nil {
			continue
		}
		if job, ok := repair.RunJob(c.Body); ok {
			return job
		}
	}
	return ""
}

// RepairJob is the job id that the choose or act Issue names as
// its run record, read fresh with the gh login for repo's host. repo is
// HOST/OWNER/REPO. The Issue must be open, in repo, not a pull request,
// labeled pending, waiting on a person (choose or act) and name a job; any
// other state is op.CodeNotFound saying which. It writes nothing.
func RepairJob(ctx context.Context, repo string, number int) (string, *op.Error) {
	parts, err := splitRepo(repo)
	if err != nil {
		return "", op.AsError(err)
	}
	host, short := parts[0], parts[1]+"/"+parts[2]
	c, err := newREST(host)
	if err != nil {
		return "", op.AsError(op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", host, err))
	}
	r := &reader{c: c, host: host}
	what := fmt.Sprintf("%s#%d", repo, number)
	var j issueStateJSON
	if err := r.get(ctx, fmt.Sprintf("%s/issues/%d", base(short), number), &j); err != nil {
		var h *api.HTTPError
		if errors.As(err, &h) && (h.StatusCode == http.StatusNotFound || h.StatusCode == http.StatusGone) {
			return "", op.AsError(op.Errorf(op.CodeNotFound, "%s does not exist", what))
		}
		return "", apiErr(op.CodeGitHubAPIFailed, "read "+what, err)
	}
	got, ok := repoOfURL(j.RepositoryURL)
	switch {
	case j.PullRequest != nil:
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s is a pull request", what))
	case !strings.EqualFold(j.State, "open"):
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s is not open", what))
	case !ok || !strings.EqualFold(got, short):
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s is not in that repository any more", what))
	}
	is := toIssue(j.issueJSON)
	if !is.Pending {
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s is not waiting on a person (no pending label)", what))
	}
	is = r.withPending(ctx, short, is)
	if is.PendingCommentError != nil {
		return "", is.PendingCommentError
	}
	if is.Repair == nil || (is.Repair.State != stateChoose && is.Repair.State != stateAct) {
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s is not waiting on a person", what))
	}
	if is.Repair.Job == "" {
		return "", op.AsError(op.Errorf(op.CodeNotFound, "%s names no run record", what))
	}
	return is.Repair.Job, nil
}
