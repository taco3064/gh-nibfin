package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what status and the Dashboard read from a Nibfin Worker
// (Proposal R4.58, R5.43, R5.46, R5.50, R5.90, R7.14; nibfin-core
// src/worker/README.md): its hosts, queue, queued and running jobs,
// diagnostics and 24-hour job records with the host key (GET /status), its counts without a credential (GET /live), and
// the registered repositories with the gh token (GET /repos). Each read
// only reads, and every value is checked before it is returned.

// WorkerStatus is GET /status.
type WorkerStatus struct {
	Hosts   []WorkerHost
	Queued  int
	Running int
	Records []JobRecord
	// Verification are the Worker's verification slots, nil when it reports
	// none.
	Verification *op.HostSlotCount
	// Invalid counts the hosts and records left out because a field is not
	// what the Worker documents.
	Invalid int
	// Jobs are the queued and running jobs in the Worker's order, and
	// Diagnostics what it found wrong in registered repositories' settings.
	// Each is nil when the Worker sends none, as one from before the field
	// does, and empty when it has nothing to list.
	Jobs        []WorkerJob
	Diagnostics []WorkerDiagnostic
	// InvalidItems counts the jobs and diagnostics left out as invalid; a
	// list that is not an array counts as one.
	InvalidItems int
}

// WorkerJob is one queued or running job (R5.43).
type WorkerJob struct {
	// Repo is OWNER/REPO; the job is about Issue or, when Issue is 0, the
	// commit SHA.
	Repo  string
	Issue int
	SHA   string
	Stage string
	// State is queued or running.
	State string
	// Host and Online name a running job's host and whether it is online;
	// "" and nil for a queued job.
	Host   string
	Online *bool
	// Waiting is the code of why the job waits, "" when it does not.
	Waiting string
}

// WorkerDiagnostic is something the Worker found wrong in a registered
// repository's settings, such as an invalid offlineRequeueMinutes (R7.14).
type WorkerDiagnostic struct {
	Repo    string
	Code    string
	Message string
}

// WorkerHost is one host registered with the Worker.
type WorkerHost struct {
	Name   string
	Login  string
	Online bool
	// Slots are its slots per provider while it is online.
	Slots map[string]int
	Busy  int
	// Verification is how many verification slots it has, nil when the
	// Worker reports none.
	Verification *int
}

// JobRecord is one finished job of the last 24 hours (R4.58).
type JobRecord struct {
	// Repo is OWNER/REPO; the job is about Issue or, when Issue is 0, the
	// commit SHA.
	Repo  string
	Issue int
	SHA   string
	Stage string
	// Host is the name of the host that ran it.
	Host string
	// StartedAt and EndedAt are RFC 3339.
	StartedAt string
	EndedAt   string
	Result    string
}

// WorkerLive holds the counts of GET /live. Job details the answer may hold
// are not read.
type WorkerLive struct {
	HostsOnline int
	HostsTotal  int
	// Slots are the online hosts' slots per provider.
	Slots   map[string]op.HostSlot
	Queued  int
	Running int
	// Verification are the Worker's verification slots, nil when it reports
	// none.
	Verification *op.HostSlotCount
}

// Registration is one repository registered with the Worker.
type Registration struct {
	// Repo is OWNER/REPO as GitHub spells it.
	Repo string
	// By is the login that registered it, "" when not reported; At when,
	// RFC 3339, "" when not reported.
	By string
	At string
}

// The shapes a Worker value must have.
var (
	readNamePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	readResultPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	readSHAPattern    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	readSlotPattern   = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
)

// millis is an epoch-milliseconds time as RFC 3339; ok is false for a
// value that is not one.
func millis(ms float64) (string, bool) {
	if ms <= 0 || ms > 1e15 {
		return "", false
	}
	return time.UnixMilli(int64(ms)).UTC().Format(time.RFC3339), true
}

// HostStatus reads GET /status with the host key, which goes only to this
// Worker's URL and never into an error.
func (rw RecordedWorker) HostStatus(ctx context.Context, key string) (WorkerStatus, error) {
	var r struct {
		Hosts []struct {
			Name   string         `json:"name"`
			Login  string         `json:"login"`
			Online bool           `json:"online"`
			Slots  map[string]int `json:"slots"`
			Busy   int            `json:"busy"`
			// Decoded apart, so a wrong value does not fail the whole answer.
			Verification json.RawMessage `json:"verification"`
		} `json:"hosts"`
		Queued       int             `json:"queued"`
		Running      int             `json:"running"`
		Verification json.RawMessage `json:"verification"`
		Records      []struct {
			Repo      string  `json:"repo"`
			Issue     int     `json:"issue"`
			SHA       string  `json:"sha"`
			Stage     string  `json:"stage"`
			Host      string  `json:"host"`
			StartedAt float64 `json:"startedAt"`
			EndedAt   float64 `json:"endedAt"`
			Result    string  `json:"result"`
		} `json:"records"`
		// Decoded entry by entry, so a wrong value affects only its entry.
		Jobs        json.RawMessage `json:"jobs"`
		Diagnostics json.RawMessage `json:"diagnostics"`
	}
	if key == "" {
		return WorkerStatus{}, op.Errorf(op.CodeWorkerMissing, "no host key to read %s/status with", rw.w.base)
	}
	if err := rw.w.send(ghretry.Once(ctx), http.MethodGet, "/status", key, nil, &r); err != nil {
		return WorkerStatus{}, err
	}
	out := WorkerStatus{Queued: max(r.Queued, 0), Running: max(r.Running, 0), Hosts: []WorkerHost{}, Records: []JobRecord{}}
	out.Verification = readSlotCount(r.Verification)
	for _, h := range r.Hosts {
		if !readNamePattern.MatchString(h.Name) || h.Login != "" && !loginPattern.MatchString(h.Login) || h.Busy < 0 {
			out.Invalid++
			continue
		}
		slots := map[string]int{}
		for p, n := range h.Slots {
			if readSlotPattern.MatchString(p) && n >= 0 {
				slots[p] = n
			}
		}
		out.Hosts = append(out.Hosts, WorkerHost{Name: h.Name, Login: h.Login, Online: h.Online, Slots: slots, Busy: h.Busy, Verification: readCount(h.Verification)})
	}
	for _, rec := range r.Records {
		start, ok1 := millis(rec.StartedAt)
		end, ok2 := millis(rec.EndedAt)
		if !ok1 || !ok2 || !op.ValidRepo(rec.Repo) || rec.Issue < 0 || rec.SHA != "" && !readSHAPattern.MatchString(rec.SHA) ||
			!op.JobStages[rec.Stage] || !readNamePattern.MatchString(rec.Host) || !readResultPattern.MatchString(rec.Result) {
			out.Invalid++
			continue
		}
		out.Records = append(out.Records, JobRecord{Repo: rec.Repo, Issue: rec.Issue, SHA: rec.SHA, Stage: rec.Stage, Host: rec.Host,
			StartedAt: start, EndedAt: end, Result: rec.Result})
	}
	var invalidJobs, invalidDiagnostics int
	out.Jobs, invalidJobs = readList(r.Jobs, readJob)
	out.Diagnostics, invalidDiagnostics = readList(r.Diagnostics, readDiagnostic)
	out.InvalidItems = invalidJobs + invalidDiagnostics
	return out, nil
}

// readCount reads a number of verification slots, 0 when negative; nil when
// the Worker sends none or something that is not a number.
func readCount(raw json.RawMessage) *int {
	var n *int
	if json.Unmarshal(raw, &n) != nil || n == nil {
		return nil
	}
	*n = max(*n, 0)
	return n
}

// readSlotCount reads the verification slots' total and busy numbers, each 0
// when negative; nil when the Worker sends none or not both numbers.
func readSlotCount(raw json.RawMessage) *op.HostSlotCount {
	var c struct {
		Total *int `json:"total"`
		Busy  *int `json:"busy"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Total == nil || c.Busy == nil {
		return nil
	}
	return &op.HostSlotCount{Total: max(*c.Total, 0), Busy: max(*c.Busy, 0)}
}

// readList reads a list of the Worker's answer entry by entry with read,
// keeping their order, and counts the entries left out. An absent list is
// nil; a value that is not an array is nil and one invalid entry.
func readList[T any](raw json.RawMessage, read func(json.RawMessage) (T, bool)) ([]T, int) {
	if raw == nil {
		return nil, 0
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, 1
	}
	out, invalid := []T{}, 0
	for _, e := range entries {
		if v, ok := read(e); ok {
			out = append(out, v)
		} else {
			invalid++
		}
	}
	return out, invalid
}

// readJob checks one job: a queued one waits and names no host; a running
// one names its host and whether it is online, and waits when it is not.
// Any well-formed waiting code is accepted, as a later Worker may add codes.
func readJob(raw json.RawMessage) (WorkerJob, bool) {
	var j struct {
		Repo    string  `json:"repo"`
		Issue   *int    `json:"issue"`
		SHA     *string `json:"sha"`
		Stage   string  `json:"stage"`
		State   string  `json:"state"`
		Host    *string `json:"host"`
		Online  *bool   `json:"online"`
		Waiting *string `json:"waiting"`
	}
	if json.Unmarshal(raw, &j) != nil || !op.ValidRepo(j.Repo) || !op.JobStages[j.Stage] ||
		(j.Issue == nil) == (j.SHA == nil) || j.Issue != nil && *j.Issue < 1 || j.SHA != nil && !readSHAPattern.MatchString(*j.SHA) ||
		j.Waiting != nil && !readResultPattern.MatchString(*j.Waiting) {
		return WorkerJob{}, false
	}
	switch j.State {
	case "queued":
		if j.Waiting == nil || j.Host != nil || j.Online != nil {
			return WorkerJob{}, false
		}
	case "running":
		if j.Host == nil || !readNamePattern.MatchString(*j.Host) || j.Online == nil || !*j.Online && j.Waiting == nil {
			return WorkerJob{}, false
		}
	default:
		return WorkerJob{}, false
	}
	out := WorkerJob{Repo: j.Repo, Stage: j.Stage, State: j.State, Online: j.Online}
	if j.Issue != nil {
		out.Issue = *j.Issue
	}
	if j.SHA != nil {
		out.SHA = *j.SHA
	}
	if j.Host != nil {
		out.Host = *j.Host
	}
	if j.Waiting != nil {
		out.Waiting = *j.Waiting
	}
	return out, true
}

// maxMessage is the most characters a diagnostic's message may have.
const maxMessage = 200

// readDiagnostic checks one diagnostic. Its code may be one this version
// does not know: the message says what is wrong.
func readDiagnostic(raw json.RawMessage) (WorkerDiagnostic, bool) {
	var d struct {
		Repo    string `json:"repo"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &d) != nil || !op.ValidRepo(d.Repo) || !readResultPattern.MatchString(d.Code) ||
		strings.TrimSpace(d.Message) == "" || utf8.RuneCountInString(d.Message) > maxMessage || strings.ContainsFunc(d.Message, unicode.IsControl) {
		return WorkerDiagnostic{}, false
	}
	return WorkerDiagnostic{Repo: d.Repo, Code: d.Code, Message: d.Message}, true
}

// Live reads GET /live, which needs no credential.
func (rw RecordedWorker) Live(ctx context.Context) (WorkerLive, error) {
	var r struct {
		Hosts struct {
			Online int `json:"online"`
			Total  int `json:"total"`
		} `json:"hosts"`
		Slots map[string]struct {
			Total int `json:"total"`
			Busy  int `json:"busy"`
		} `json:"slots"`
		Queued       int             `json:"queued"`
		Running      int             `json:"running"`
		Verification json.RawMessage `json:"verification"`
	}
	if err := rw.w.send(ctx, http.MethodGet, "/live", "", nil, &r); err != nil {
		return WorkerLive{}, err
	}
	out := WorkerLive{HostsOnline: max(r.Hosts.Online, 0), HostsTotal: max(r.Hosts.Total, 0), Queued: max(r.Queued, 0), Running: max(r.Running, 0),
		Slots: map[string]op.HostSlot{}}
	for p, s := range r.Slots {
		if readSlotPattern.MatchString(p) {
			out.Slots[p] = op.HostSlot{Provider: p, Total: max(s.Total, 0), Busy: max(s.Busy, 0)}
		}
	}
	out.Verification = readSlotCount(r.Verification)
	return out, nil
}

// Registrations reads GET /repos with the gh token: every repository
// registered with the Worker, with who registered it and when.
func (rw RecordedWorker) Registrations(ctx context.Context) ([]Registration, error) {
	return rw.w.registrations(ctx)
}

// OwnerType is User or Organization.
func (rw RecordedWorker) OwnerType() string { return rw.o.Type }

func (w worker) registrations(ctx context.Context) ([]Registration, error) {
	var r struct {
		Repos []struct {
			Repo string          `json:"repo"`
			By   json.RawMessage `json:"by"`
			At   json.RawMessage `json:"at"`
		} `json:"repos"`
	}
	if err := w.call(ctx, http.MethodGet, "/repos", &r); err != nil {
		return nil, err
	}
	out := []Registration{}
	for _, x := range r.Repos {
		if !op.ValidRepo(x.Repo) {
			continue
		}
		reg := Registration{Repo: x.Repo}
		var by string
		if json.Unmarshal(x.By, &by) == nil && loginPattern.MatchString(by) {
			reg.By = by
		}
		reg.At = timeOf(x.At)
		out = append(out, reg)
	}
	return out, nil
}

// timeOf reads a time the Worker gives as epoch milliseconds or as an
// RFC 3339 string; "" for anything else.
func timeOf(raw json.RawMessage) string {
	var ms float64
	if json.Unmarshal(raw, &ms) == nil {
		s, _ := millis(ms)
		return s
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(s)); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}
