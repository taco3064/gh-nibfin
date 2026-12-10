package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what status and the Dashboard read from the Nibfin Worker
// (Proposal R5.43, R5.46, R5.90): its counts without a credential (GET
// /live). The reads that need a host key (hosts, queue, jobs, records) or the
// account's identity (registered repositories) do not work with the shared
// Worker yet and say so.

// WorkerStatus is what a host reads of the Worker.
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

// SharedWorker is the built-in Nibfin Worker as status reads it.
type SharedWorker struct{}

// URL is the Worker's URL.
func (SharedWorker) URL() string { return nibfinapp.Current().WorkerURL }

// OwnerLogin is "": the shared Worker belongs to no one account of the user.
func (SharedWorker) OwnerLogin() string { return "" }

// OwnerType is "", as OwnerLogin.
func (SharedWorker) OwnerType() string { return "" }

// HostStatus would read the Worker with the host key.
func (SharedWorker) HostStatus(context.Context, string) (WorkerStatus, error) {
	return WorkerStatus{}, nibfinapp.NotMoved("reading hosts and jobs in status")
}

// Registrations would read the repositories registered with the Worker.
func (SharedWorker) Registrations(context.Context) ([]Registration, error) {
	return nil, nibfinapp.NotMoved("listing registered repositories in status")
}

var readSlotPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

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

// Live reads GET /live, which needs no credential.
func (SharedWorker) Live(ctx context.Context) (WorkerLive, error) {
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
	if err := nibfinapp.Send(ctx, http.MethodGet, "/live", "", nil, &r); err != nil {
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
