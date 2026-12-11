package op

import "context"

// This file is the exclusion state of a pending Issue as the shared Nibfin
// Worker reads and answers it (Proposal R5.20, R9.52–R9.56). The types are the
// Worker's answers (nibfin-core src/worker/README.md, "Exclusion"); they live
// here so that the Worker client, status and resume share them.

// States of a pending Issue as the Worker names them.
const (
	ExclusionRepairing        = "repairing"
	ExclusionWaitingForChoice = "waiting-for-choice"
	ExclusionNeedsPerson      = "needs-person"
)

// Exclusion is the exclusion state of an Issue.
type Exclusion struct {
	URL     string `json:"url"`
	Pending bool   `json:"pending"`
	Paused  bool   `json:"paused"`
	// State is "" without the pending label.
	State    string            `json:"state"`
	Reason   string            `json:"reason"`
	Category string            `json:"category"`
	Done     string            `json:"done"`
	Advice   string            `json:"advice"`
	Options  []ExclusionOption `json:"options"`
	Steps    []ExclusionStep   `json:"steps"`
	// BugReport is what to file at Nibfin for a Nibfin process error.
	BugReport *ExclusionBugReport `json:"bug_report"`
	// Record is the repair record that covers the stop, nil when none does;
	// Ref is what an answer to it sends back.
	Record *ExclusionRecord `json:"record"`
	// Cause is the comment that explains the stop.
	Cause *ExclusionCause `json:"cause"`
	// Newest is the newest comment after the record that Core can take as
	// the decision.
	Newest *ExclusionDecision `json:"newest"`
	You    struct {
		Login     string `json:"login"`
		CanAnswer bool   `json:"can_answer"`
	} `json:"you"`
}

// ExclusionRecord is a repair record comment.
type ExclusionRecord struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
	Ref string `json:"ref"`
}

// ExclusionCause is the pending or scope-request comment of a stop.
type ExclusionCause struct {
	URL string `json:"url"`
}

// ExclusionOption is one numbered option of a record waiting for a choice.
type ExclusionOption struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Consequence string `json:"consequence"`
	IssueChange string `json:"issue_change"`
	Recommended bool   `json:"recommended"`
}

// ExclusionStep is one follow-up step a person takes.
type ExclusionStep struct {
	Text    string `json:"text"`
	Link    string `json:"link"`
	Command string `json:"command"`
}

// ExclusionBugReport is a bug report for Nibfin.
type ExclusionBugReport struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// ExclusionDecision is a decision comment; Option is nil for the author's own
// words.
type ExclusionDecision struct {
	Author string `json:"author"`
	Option *int   `json:"option"`
}

// ExclusionReply is the answer to a record: the ref that was read and either
// Option or Reply.
type ExclusionReply struct {
	// Repo is OWNER/REPO.
	Repo   string `json:"repo"`
	Issue  int    `json:"issue"`
	Ref    string `json:"ref"`
	Option int    `json:"option,omitempty"`
	Reply  string `json:"reply,omitempty"`
}

// ExclusionAnswered is what an answer wrote and what it read back.
type ExclusionAnswered struct {
	ReadBack *ExclusionReadBack `json:"read_back"`
}

// ExclusionReadBack is the decision comment and the labels as read after an
// answer.
type ExclusionReadBack struct {
	Decision struct {
		Confirmed bool               `json:"confirmed"`
		Newest    *ExclusionDecision `json:"newest"`
	} `json:"decision"`
	Labels struct {
		Confirmed bool     `json:"confirmed"`
		Remaining []string `json:"remaining"`
	} `json:"labels"`
}

// ExclusionSide calls the Worker's exclusion routes with the App user token.
// internal/cmd sets Exclusions; tests replace it. A needed authorization that
// io cannot reach is ErrAuthNeeded. A refusal of the Worker is an error that
// has a WorkerCode method.
type ExclusionSide interface {
	ReadExclusion(ctx context.Context, io AuthIO, repo string, issue int) (Exclusion, error)
	// AnswerExclusion is sent once.
	AnswerExclusion(ctx context.Context, io AuthIO, reply ExclusionReply) (ExclusionAnswered, error)
}

// Exclusions is how resume --option and --reply reach the Worker.
var Exclusions ExclusionSide
