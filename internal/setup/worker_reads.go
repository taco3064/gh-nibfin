package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what status and the Dashboard read from a Nibfin Worker
// (Proposal R4.58, R5.43, R5.46, R5.50, R5.90; nibfin-core
// src/worker/README.md): its hosts, queue and 24-hour job records with the
// host key (GET /status), its counts without a credential (GET /live), and
// the registered repositories with the gh token (GET /repos). Each read
// only reads, and every value is checked before it is returned.

// WorkerStatus is GET /status.
type WorkerStatus struct {
	Hosts   []WorkerHost
	Queued  int
	Running int
	Records []JobRecord
	// Invalid counts the hosts and records left out because a field is not
	// what the Worker documents.
	Invalid int
}

// WorkerHost is one host registered with the Worker.
type WorkerHost struct {
	Name   string
	Login  string
	Online bool
	// Slots are its slots per provider while it is online.
	Slots map[string]int
	Busy  int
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

// WorkerLive is GET /live: counts only, without any host, Runner,
// repository or Issue name.
type WorkerLive struct {
	HostsOnline int
	HostsTotal  int
	// Slots are the online hosts' slots per provider.
	Slots   map[string]op.HostSlot
	Queued  int
	Running int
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
		} `json:"hosts"`
		Queued  int `json:"queued"`
		Running int `json:"running"`
		Records []struct {
			Repo      string  `json:"repo"`
			Issue     int     `json:"issue"`
			SHA       string  `json:"sha"`
			Stage     string  `json:"stage"`
			Host      string  `json:"host"`
			StartedAt float64 `json:"startedAt"`
			EndedAt   float64 `json:"endedAt"`
			Result    string  `json:"result"`
		} `json:"records"`
	}
	if key == "" {
		return WorkerStatus{}, op.Errorf(op.CodeWorkerMissing, "no host key to read %s/status with", rw.w.base)
	}
	if err := rw.w.send(ghretry.Once(ctx), http.MethodGet, "/status", key, nil, &r); err != nil {
		return WorkerStatus{}, err
	}
	out := WorkerStatus{Queued: max(r.Queued, 0), Running: max(r.Running, 0), Hosts: []WorkerHost{}, Records: []JobRecord{}}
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
		out.Hosts = append(out.Hosts, WorkerHost{Name: h.Name, Login: h.Login, Online: h.Online, Slots: slots, Busy: h.Busy})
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
	return out, nil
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
		Queued  int `json:"queued"`
		Running int `json:"running"`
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
