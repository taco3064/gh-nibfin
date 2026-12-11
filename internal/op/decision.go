package op

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// exclusionHost is the only GitHub host with the Nibfin Worker.
const exclusionHost = "github.com"

// replyBody is the comment a reply posts: the text trimmed as JavaScript
// trims, inner line endings as given.
func replyBody(reply string) string {
	return strings.TrimFunc(reply, func(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF })
}

var (
	markedDecision = regexp.MustCompile(`^<!-- nibfin:decision option=([1-9][0-9]*) -->$`)
	bareDecision   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// replyOption is the option Core reads a reply as: a reply that is only a
// number, or one that starts with the decision marker. 0 is the person's own
// words.
func replyOption(body string) int {
	first, _, _ := strings.Cut(body, "\n")
	v := ""
	if m := markedDecision.FindStringSubmatch(replyBody(first)); m != nil {
		v = m[1]
	} else if bareDecision.MatchString(body) {
		v = body
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}

// printable drops control characters from record text, which is partly
// agent-written, before it reaches a terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// printableText is printable for a text of several lines: it keeps the
// line breaks.
func printableText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n"))
}

// said describes the newest decision comment after the record, which Core
// takes as the decision when its author can write.
func said(n *ExclusionDecision) string {
	switch {
	case n == nil:
		return "no decision"
	case n.Option == nil:
		return "a reply by " + printable(n.Author)
	}
	return fmt.Sprintf("option %d by %s", *n.Option, printable(n.Author))
}

// decisionOp is resume --option N or --reply TEXT: it answers the repair
// record that covers the Issue's stop (R4.51, R9.54) through the Worker,
// which writes the decision comment, removes pause and pending as resume does
// and reads both back (R5.20).
type decisionOp struct {
	// label describes the label change as resume plans it.
	label  *labelOp
	option int
	// reply is --reply as given; "" for --option.
	reply string
	// io is how Apply authorizes the Nibfin App when it must.
	io AuthIO

	// Resolved by Plan.
	planned bool
	ref     issueRef
	url     string
	// body is the reply as posted; "" for --option.
	body string
	// authorize is the authorization item, nil with a usable token.
	authorize *Step
	// view is what the Worker read before the answer.
	view Exclusion

	// readBack is the answer's read-back, nil without an answer. lost is
	// true when the answer was sent and none came back.
	readBack *ExclusionReadBack
	lost     bool
}

// flag is the flag that gives the decision.
func (d *decisionOp) flag() string {
	if d.reply != "" {
		return "--reply"
	}
	return "--option"
}

// repo is OWNER/REPO.
func (d *decisionOp) repo() string { return d.ref.Owner + "/" + d.ref.Name }

// chosen is the option the decision names, 0 for words of one's own.
func (d *decisionOp) chosen() int {
	if d.reply != "" {
		return replyOption(d.body)
	}
	return d.option
}

// decisionStep is the plan item of the decision comment. For --reply its
// Detail is the comment body, with control characters other than line breaks
// dropped for the terminal. Without a read of the record it is known only
// after the authorization.
func (d *decisionOp) decisionStep() Step {
	st := Step{ID: "decision:" + d.url, Action: "add comment", Target: d.url}
	login := d.view.You.Login
	if d.reply != "" {
		st.Detail = printableText(d.body)
	} else {
		st.Detail = "decision for option " + strconv.Itoa(d.option)
		for _, o := range d.view.Options {
			if o.Number == d.option {
				st.Detail = fmt.Sprintf("decision for option %d, %q", o.Number, o.Title)
				if o.Recommended {
					st.Detail += " (recommended)"
				}
			}
		}
	}
	if login == "" {
		st.AfterStart = true
		return st
	}
	n := d.chosen()
	st.Next = "a reply by " + printable(login)
	if n != 0 {
		st.Next = fmt.Sprintf("option %d by %s", n, printable(login))
	}
	newest := d.view.Newest
	st.Current = said(newest)
	// The Worker gives no text, so a repeated reply in one's own words shows
	// as a change; the Worker then writes nothing.
	if n != 0 && newest != nil && newest.Option != nil && *newest.Option == n && strings.EqualFold(newest.Author, login) {
		st.NoChange = true
		st.Detail = "already your newest decision: " + st.Detail
	}
	return st
}

// labelsOf are label nodes of the names.
func labelsOf(names []string) []labelNode {
	out := make([]labelNode, len(names))
	for k, n := range names {
		out[k] = labelNode{Name: n}
	}
	return out
}

// labelStep is the plan item of the label change, built as resume builds it.
func (d *decisionOp) labelStep() Step {
	if d.view.You.Login == "" {
		return Step{ID: "issue:" + d.url, Action: "remove label", Target: d.url, Next: d.label.target(), AfterStart: true}
	}
	var names []string
	if d.view.Paused {
		names = append(names, "pause")
	}
	if d.view.Pending {
		names = append(names, "pending")
	}
	return d.label.step(issueState{url: d.url, current: d.label.state(labelsOf(names)), labelIDs: names, names: names})
}

// workerCode is the Worker's code of a refusal, "" when err is none.
func workerCode(err error) string {
	var w interface{ WorkerCode() string }
	if errors.As(err, &w) {
		return w.WorkerCode()
	}
	return ""
}

// mapExclusion gives a Worker refusal its op cause.
func (d *decisionOp) mapExclusion(err error) error {
	msg := ""
	if err != nil {
		msg = printable(err.Error())
	}
	switch workerCode(err) {
	case "RECORD_CHANGED":
		return Errorf(CodeNotApplied, "the repair record of %s changed; run gh nibfin status again", d.url)
	case "NOT_PENDING", "NOT_WAITING_FOR_CHOICE", "OPTION_UNKNOWN", "REPLY_INVALID", "WRITE_PERMISSION_REQUIRED":
		return Errorf(CodeInvalidArgument, "%s: %s", d.url, msg)
	case "ISSUE_HISTORY_TOO_LONG":
		return Errorf(CodeWorkerError, "%s; see %s", msg, d.url)
	case "ISSUE_NOT_FOUND":
		return Errorf(CodeNotFound, "not found: %s", d.url)
	}
	return err
}

// read reads the exclusion state and refuses, before any write, an answer
// that must not be written (R9.54, R9.56).
func (d *decisionOp) read(ctx context.Context, io AuthIO) error {
	view, err := Exclusions.ReadExclusion(ctx, io, d.repo(), d.ref.Number)
	if err != nil {
		if errors.Is(err, ErrAuthNeeded) {
			return err
		}
		return d.mapExclusion(err)
	}
	if !view.Pending {
		return Errorf(CodeInvalidArgument, "%s has no pending label, so there is no repair record to answer; use resume without %s", d.url, d.flag())
	}
	if view.State != ExclusionWaitingForChoice {
		state := "act"
		if view.State == ExclusionRepairing {
			state = "repairing"
		}
		return Errorf(CodeInvalidArgument, "%s is in the %s repair state (%s), not choose; only choose has options to answer", d.url, state, printable(view.Reason))
	}
	if !view.You.CanAnswer {
		return Errorf(CodeInvalidArgument, "answering needs write permission on %s", d.repo())
	}
	if d.reply == "" {
		var nums []string
		listed, recommended := false, ""
		for _, o := range view.Options {
			nums = append(nums, strconv.Itoa(o.Number))
			listed = listed || o.Number == d.option
			if o.Recommended {
				recommended = strconv.Itoa(o.Number)
			}
		}
		if !listed {
			return Errorf(CodeInvalidArgument, "%d is not an option of %s; the options are %s (recommended: %s)", d.option, d.url, strings.Join(nums, ", "), recommended)
		}
	}
	d.view = view
	return nil
}

// Plan checks the decision (exactly one of --option N, N ≥ 1, and a reply
// that is not blank) and that there is exactly one Issue, then reads the
// exclusion state: it must wait for a choice, with option N for --option. The
// plan reaches nobody: without a usable token Apply authorizes and reads.
func (d *decisionOp) Plan(ctx context.Context) (Plan, error) {
	p := Plan{Operation: d.label.name}
	d.planned, d.authorize, d.view, d.readBack, d.lost = false, nil, Exclusion{}, nil, false
	switch {
	case d.option != 0 && d.reply != "":
		return p, Errorf(CodeInvalidArgument, "--option and --reply cannot be used together; answer with one of them")
	case d.reply != "":
		if d.body = replyBody(d.reply); d.body == "" {
			return p, Errorf(CodeInvalidArgument, "--reply is empty; write the decision in your own words")
		}
	case d.option < 1:
		return p, Errorf(CodeInvalidArgument, "--option must be 1 or more, got %d", d.option)
	}
	refs, err := parseIssueRefs(d.label.params.Repo, d.label.params.Issues)
	if err != nil {
		return p, err
	}
	if len(refs) != 1 {
		return p, Errorf(CodeInvalidArgument, "%s answers one Issue; %d were given", d.flag(), len(refs))
	}
	d.ref = refs[0]
	if d.ref.Host != exclusionHost {
		return p, Errorf(CodeInvalidArgument, "%s works only with repositories on %s, not on %s: the Nibfin Worker exists only there", d.flag(), exclusionHost, d.ref.Host)
	}
	if Exclusions == nil {
		return p, Errorf(CodeInvalidArgument, "%s: no access to the Nibfin Worker", d.flag())
	}
	d.url = fmt.Sprintf("https://%s/%s/issues/%d", d.ref.Host, d.repo(), d.ref.Number)
	p.Repo = d.ref.Host + "/" + d.repo()

	err = d.read(ctx, AuthIO{})
	switch {
	case errors.Is(err, ErrAuthNeeded):
		d.authorize = &Step{ID: "login:nibfin", Action: "authorize", Target: "Nibfin App", Detail: "with a device code; the token is kept on this machine", Current: "not authorized", Next: "authorized"}
		p.Steps = []Step{*d.authorize}
	case err != nil:
		return p, err
	default:
		if d.view.URL != "" {
			d.url = d.view.URL
		}
		p.Steps = []Step{}
	}
	p.Steps = append(p.Steps, d.decisionStep(), d.labelStep())
	d.planned = true
	return p, nil
}

// Apply authorizes and reads when Plan could not, then sends the answer once.
// A refusal writes nothing.
func (d *decisionOp) Apply(ctx context.Context, _ Plan) error {
	if !d.planned {
		return fmt.Errorf("%s: apply before plan", d.label.name)
	}
	if d.authorize != nil {
		Started(ctx, *d.authorize)
		if err := d.read(ctx, d.io); err != nil {
			// A refused answer was read with a successful authorization.
			if c := Code(err); c == CodeInvalidArgument || c == CodeNotFound {
				Done(ctx, *d.authorize)
			} else {
				Failed(ctx, *d.authorize, err)
			}
			Failed(ctx, d.decisionStep(), err)
			Failed(ctx, d.labelStep(), Errorf(CodeNotApplied, "not started: %v", err))
			return err
		}
		Done(ctx, *d.authorize)
	}
	st, labels := d.decisionStep(), d.labelStep()
	items := []Step{labels}
	if !st.NoChange {
		items = []Step{st, labels}
	}
	b := StartAll(ctx, items)
	reply := ExclusionReply{Repo: d.repo(), Issue: d.ref.Number, Option: d.option, Reply: d.body}
	if d.view.Record != nil {
		reply.Ref = d.view.Record.Ref
	}
	answered, err := Exclusions.AnswerExclusion(ctx, d.io, reply)
	if err != nil {
		d.lost = workerCode(err) == "" && Code(err) == CodeWorkerError
		err = d.mapExclusion(err)
		b.Close(err)
		return err
	}
	d.readBack = answered.ReadBack
	b.Close(nil)
	return nil
}

// ReadBackAfterApplyError reports a lost answer: the labels are read then.
func (d *decisionOp) ReadBackAfterApplyError() bool { return d.lost }

// ReadBack reports the answer's read-back: the decision is confirmed only
// when the newest decision comment is the one answered with. Without an
// answer the labels are read again and the decision is not claimed.
func (d *decisionOp) ReadBack(ctx context.Context, _ Plan) (Result, error) {
	if !d.planned {
		return nil, fmt.Errorf("%s: read back before plan", d.label.name)
	}
	st, labels := d.decisionStep(), d.labelStep()
	var checks Checks
	if d.authorize != nil {
		checks.Expect(*d.authorize)
	}
	checks.Expect(st, labels)
	if d.authorize != nil {
		checks.Set(*d.authorize, true, "authorized", "")
	}
	r := Result{}
	var remaining []string
	var decisionErr error
	switch rb := d.readBack; {
	case rb != nil:
		state := said(rb.Decision.Newest)
		if rb.Decision.Confirmed {
			checks.Set(st, true, state, "")
		} else {
			reason := "the newest decision is " + state
			checks.Set(st, false, state, reason)
			decisionErr = Errorf(CodeNotApplied, "%s: your decision on %s is not the newest decision: %s", d.label.name, d.url, reason)
		}
		if !rb.Labels.Confirmed {
			for _, n := range rb.Labels.Remaining {
				remaining = append(remaining, printable(n))
			}
			if len(remaining) == 0 {
				remaining = d.label.remove
			}
		}
	case d.lost:
		view, err := Exclusions.ReadExclusion(ctx, AuthIO{}, d.repo(), d.ref.Number)
		if err != nil {
			err = d.mapExclusion(err)
			return checks.Fill(r, nil, err), err
		}
		checks.Set(st, false, "", "could not be read back")
		decisionErr = Errorf(CodeNotApplied, "%s: your decision on %s could not be read back", d.label.name, d.url)
		if view.Paused {
			remaining = append(remaining, "pause")
		}
		if view.Pending {
			remaining = append(remaining, "pending")
		}
	default:
		err := Errorf(CodeNotApplied, "%s: no answer to read back", d.label.name)
		return checks.Fill(r, nil, err), err
	}
	state := d.label.state(labelsOf(remaining))
	if len(remaining) > 0 {
		has := "has " + labelNames(labelsOf(remaining))
		checks.Set(labels, false, state, has)
		return checks.Fill(r, nil, nil), Errorf(CodeNotApplied, "%s not applied: %s %s", d.label.name, d.url, has)
	}
	r[d.url] = d.label.done
	checks.Set(labels, true, state, "")
	return checks.Fill(r, nil, nil), decisionErr
}
