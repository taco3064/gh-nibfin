package nibfinapp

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

// This file reads GET /status with a host key (Proposal R4.58, R5.43, R7.14):
// an installation's hosts, queue, queued and running jobs, diagnostics and
// 24-hour job records. Every value is checked before it is returned.

// WorkerStatus is what a host reads of the Worker.
type WorkerStatus struct {
	Hosts   []WorkerHost
	Queued  int
	Running int
	Records []JobRecord
	// Verification are the Worker's verification slots, nil when it reports
	// none.
	Verification *op.HostSlotCount
	// Shared is the concurrent jobs of the stations online and how many are
	// busy, nil when the Worker reports none.
	Shared *op.HostSlotCount
	// Invalid counts the hosts and records left out because a field is not
	// what the Worker documents.
	Invalid int
	// Jobs are the queued and running jobs in the Worker's order, and
	// Diagnostics what it found wrong in registered repositories' settings.
	// Each is nil when the Worker sends none, and empty when it has nothing
	// to list.
	Jobs        []WorkerJob
	Diagnostics []WorkerDiagnostic
	// InvalidItems counts the jobs and diagnostics left out as invalid.
	InvalidItems int
}

// WorkerJob is one queued or running job (R5.43).
type WorkerJob struct {
	// Repo is OWNER/REPO; the job is about Issue or, when Issue is 0, the
	// commit SHA. A verify job has neither: it is about its repository only.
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
	// Station names the station a queued job waits on, "" when the Worker
	// names none.
	Station string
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
	// Shared is its concurrent jobs and how many are busy, nil when the
	// Worker reports none.
	Shared *op.HostSlotCount
	// Verification is how many verification slots it has, nil when the
	// Worker reports none.
	Verification *int
	// JobLimit is the most concurrent jobs of the whole station and
	// SharesPlaces whether another account shares its places; each is nil
	// when the Worker does not say.
	JobLimit     *int
	SharesPlaces *bool
}

// JobRecord is one finished job of the last 24 hours (R4.58).
type JobRecord struct {
	// Repo is OWNER/REPO; the job is about Issue or, when Issue is 0, the
	// commit SHA. A verify job has neither: it is about its repository only.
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

// HostStatus reads GET /status of the installation with the host key, which
// goes only to the built-in Worker URL and never into an error.
func HostStatus(ctx context.Context, id int64, key string) (WorkerStatus, error) {
	if key == "" {
		return WorkerStatus{}, op.Errorf(op.CodeWorkerMissing, "no host key to read %s%s with", Current().WorkerURL, under(id, "/status"))
	}
	return readStatus(ctx, id, key)
}

// UserStatus reads the same answer with the Nibfin App user token, which the
// Worker limits to that user's scope of the installation (R2.13, R14.17).
func UserStatus(ctx context.Context, id int64, token string) (WorkerStatus, error) {
	if token == "" {
		return WorkerStatus{}, op.Errorf(op.CodeWorkerMissing, "no user token to read %s%s with", Current().WorkerURL, under(id, "/status"))
	}
	return readStatus(ctx, id, token)
}

// readStatus reads GET /status of the installation with the bearer credential.
func readStatus(ctx context.Context, id int64, key string) (WorkerStatus, error) {
	var r struct {
		Hosts []struct {
			Name   string         `json:"name"`
			Login  string         `json:"login"`
			Online bool           `json:"online"`
			Slots  map[string]int `json:"slots"`
			Busy   int            `json:"busy"`
			// Decoded apart, so a wrong value does not fail the whole answer.
			Verification json.RawMessage `json:"verification"`
			Shared       json.RawMessage `json:"shared"`
			JobLimit     json.RawMessage `json:"jobLimit"`
			SharesPlaces json.RawMessage `json:"sharesPlaces"`
		} `json:"hosts"`
		Queued       int             `json:"queued"`
		Running      int             `json:"running"`
		Verification json.RawMessage `json:"verification"`
		Shared       json.RawMessage `json:"shared"`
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
	if err := Send(ghretry.Once(ctx), http.MethodGet, under(id, "/status"), key, nil, &r); err != nil {
		return WorkerStatus{}, err
	}
	out := WorkerStatus{Queued: max(r.Queued, 0), Running: max(r.Running, 0), Hosts: []WorkerHost{}, Records: []JobRecord{}}
	out.Verification, out.Shared = readSlotCount(r.Verification), readSlotCount(r.Shared)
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
		out.Hosts = append(out.Hosts, WorkerHost{Name: h.Name, Login: h.Login, Online: h.Online, Slots: slots, Busy: h.Busy, Verification: readCount(h.Verification), Shared: readSlotCount(h.Shared),
			JobLimit: readJobLimit(h.JobLimit), SharesPlaces: readFlag(h.SharesPlaces)})
	}
	for _, rec := range r.Records {
		start, ok1 := millis(rec.StartedAt)
		end, ok2 := millis(rec.EndedAt)
		if !ok1 || !ok2 || !op.ValidRepo(rec.Repo) || rec.Issue < 0 || rec.SHA != "" && !readSHAPattern.MatchString(rec.SHA) ||
			!op.ValidJobStage(rec.Stage) || !readNamePattern.MatchString(rec.Host) || !readResultPattern.MatchString(rec.Result) {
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

// readJobLimit reads a station's job limit; nil when the Worker sends none,
// something that is not a number or a negative one.
func readJobLimit(raw json.RawMessage) *int {
	var n *int
	if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 {
		return nil
	}
	return n
}

// readFlag reads a boolean; nil when the Worker sends none or something else.
func readFlag(raw json.RawMessage) *bool {
	var b *bool
	if json.Unmarshal(raw, &b) != nil {
		return nil
	}
	return b
}

// readSlotCount reads a total and busy pair, each 0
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

// readJob checks one job: it is about an Issue or a commit, never both, and
// only a verify job may be about neither. A queued one waits and names no
// host; a running one names its host and whether it is online, and waits when
// it is not. A queued one may name the station it waits on; a name that is not
// well formed is left out and the job is kept.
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
		// Decoded apart, so a wrong value does not leave the job out.
		Station json.RawMessage `json:"station"`
	}
	if json.Unmarshal(raw, &j) != nil || !op.ValidRepo(j.Repo) || !op.ValidJobStage(j.Stage) ||
		j.Issue != nil && j.SHA != nil || j.Issue == nil && j.SHA == nil && j.Stage != "verify" || j.Issue != nil && *j.Issue < 1 || j.SHA != nil && !readSHAPattern.MatchString(*j.SHA) ||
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
	var station string
	if j.State == "queued" && json.Unmarshal(j.Station, &station) == nil && readNamePattern.MatchString(station) {
		out.Station = station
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
