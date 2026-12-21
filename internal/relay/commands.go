package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The four commands MCP relays (nibfin-core src/host/README.md).
const (
	cmdUpgrade = "upgrade"
	cmdJobs    = "jobs"
	cmdRemove  = "remove_provider"
	cmdServe   = "serve_installation"
)

// command is a validated request: the only values that reach an argument are
// an integer, auto, claude and an installation id.
type command struct {
	name string
	// jobs is N or auto; provider is the provider to remove, or the one
	// station add names; installation is the installation to serve.
	jobs         string
	provider     string
	installation int64
}

// command validates the request's command and value.
func (r *Relay) command(q request) (command, error) {
	c := command{name: q.Command}
	v := bytes.TrimSpace(q.Value)
	null := len(v) == 0 || string(v) == "null"
	switch q.Command {
	case cmdUpgrade:
		if !null {
			return c, fmt.Errorf("upgrade takes no value")
		}
	case cmdJobs:
		var s string
		var n int
		switch {
		case json.Unmarshal(v, &s) == nil && s == "auto":
			c.jobs = "auto"
		case json.Unmarshal(v, &n) == nil && n >= 1 && n <= 64 && string(v) == strconv.Itoa(n):
			c.jobs = strconv.Itoa(n)
		default:
			return c, fmt.Errorf("the value of jobs is a count from 1 to 64 or \"auto\"")
		}
	case cmdRemove:
		var s string
		if json.Unmarshal(v, &s) != nil || s != "claude" {
			return c, fmt.Errorf("the value of remove_provider is claude")
		}
		c.provider = s
	case cmdServe:
		var n int64
		if json.Unmarshal(v, &n) != nil || n <= 0 || string(v) != strconv.FormatInt(n, 10) {
			return c, fmt.Errorf("the value of serve_installation is an installation id")
		}
		c.installation = n
	default:
		return c, fmt.Errorf("%q is not a command the relay runs", q.Command)
	}
	return c, nil
}

// output is what a gh nibfin --json run printed: {plan, result} on success,
// {code, message, plan?, command?} on failure.
type output struct {
	Plan    json.RawMessage `json:"plan"`
	Result  json.RawMessage `json:"result"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Command string          `json:"command"`
}

// child is one gh nibfin run, parsed.
type child struct {
	raw  json.RawMessage
	out  output
	ok   bool
	exit int
	argv []string
}

// nibfin runs gh nibfin with args and reads the one JSON object it prints.
func (r *Relay) nibfin(ctx context.Context, args ...string) (child, error) {
	argv := append([]string{r.GH, "nibfin"}, args...)
	run, err := r.Exec(ctx, argv)
	if err != nil {
		return child{}, err
	}
	c := child{exit: run.Exit, argv: argv}
	dec := json.NewDecoder(bytes.NewReader(run.Stdout))
	var raw json.RawMessage
	if dec.Decode(&raw) == nil && json.Unmarshal(raw, &c.out) == nil && (c.out.Code != "" || c.out.Result != nil) {
		c.raw, c.ok = raw, true
	}
	return c, nil
}

// providerFirst returns claude when the station has it; that provider carries
// the station's job count.
func (r *Relay) providerFirst() (string, bool) {
	b, err := readSettings(r.Dir)
	if err != nil {
		return "", false
	}
	set, err := runners.ParseSettings(b)
	if err != nil {
		return "", false
	}
	for _, p := range set.ProviderNames() {
		if p == "claude" {
			return p, true
		}
	}
	return "", false
}

// needsProvider reports whether the command runs station add, which names a
// provider the station already has.
func (c command) needsProvider() bool { return c.name == cmdJobs || c.name == cmdServe }

// run runs the command line of the request and maps what it printed.
func (c command) run(ctx context.Context, r *Relay, apply bool) Result {
	switch c.name {
	case cmdUpgrade:
		return c.upgrade(ctx, r, apply)
	case cmdRemove:
		return c.finish(ctx, r, apply, []string{"station", "remove", c.provider})
	}
	add := []string{"station", "add", c.provider}
	if c.name == cmdJobs {
		return c.finish(ctx, r, apply, append(add, "--jobs", c.jobs, "--no-prompt"))
	}
	add = append(add, "--no-prompt")
	// serve_installation: the plan decides first, and nothing is applied when
	// the installation is not in it.
	first := c.finish(ctx, r, false, add)
	if first.State != StateDone {
		return first
	}
	if !planServes(first.Output, c.installation) {
		return Result{State: StateRefused, Code: CodeNotServed, Output: first.Output,
			Message: fmt.Sprintf("the station serves the installations where you registered a repository: run gh nibfin init in a repository of installation %d first", c.installation)}
	}
	if !apply {
		return first
	}
	res := c.finish(ctx, r, true, add)
	if res.State == StateDone && !served(res.Output, c.installation) {
		return Result{State: StateFailed, Code: CodeNotServed, Output: res.Output, Message: fmt.Sprintf("the station does not serve installation %d after station add", c.installation)}
	}
	return res
}

// finish runs gh nibfin args --json, with --yes for apply, and maps it.
func (c command) finish(ctx context.Context, r *Relay, apply bool, args []string) Result {
	args = append(slices.Clone(args), "--json")
	if apply {
		args = append(args, "--yes")
	}
	ch, err := r.nibfin(ctx, args...)
	if err != nil {
		return Result{State: StateFailed, Code: CodeRelayFailed, Message: "cannot run gh nibfin: " + err.Error()}
	}
	return c.mapResult(ch, apply, args)
}

// mapResult is the table of a gh nibfin --json run to a result.
func (c command) mapResult(ch child, apply bool, args []string) Result {
	if !ch.ok {
		return Result{State: StateFailed, Code: CodeRelayFailed, Message: fmt.Sprintf("gh nibfin %s exited with status %d and printed no JSON object", strings.Join(args, " "), ch.exit)}
	}
	o := ch.out
	switch {
	case o.Code == "" && o.Result != nil:
		return Result{State: StateDone, Output: ch.raw}
	case o.Code == op.CodeConfirmationRequired && !apply:
		return Result{State: StateDone, Output: ch.raw}
	case o.Code == op.CodeNoStations && c.name == cmdRemove:
		// The provider is already gone, as after a rerun of an applied removal.
		return Result{State: StateDone, Code: o.Code, Message: o.Message, Output: ch.raw}
	case o.Code == op.CodeAuthUnavailable:
		cmd := o.Command
		if cmd == "" {
			cmd = authorizeCommand
		}
		return Result{State: StateAuthNeeded, Code: o.Code, Command: cmd, Message: o.Message, Output: ch.raw}
	case o.Code == op.CodeLoginNeeded:
		return Result{State: StateLoginNeeded, Code: o.Code, Command: o.Command, Message: o.Message, Output: ch.raw}
	}
	return Result{State: StateFailed, Code: o.Code, Command: o.Command, Message: o.Message, Output: ch.raw}
}

// plan is the plan of a station add output, whether it succeeded or ended in
// confirmation_required.
func planOf(raw json.RawMessage) (op.Plan, bool) {
	var o output
	var p op.Plan
	if json.Unmarshal(raw, &o) != nil || o.Plan == nil || json.Unmarshal(o.Plan, &p) != nil {
		return p, false
	}
	return p, true
}

func planServes(raw json.RawMessage, installation int64) bool {
	p, ok := planOf(raw)
	return ok && op.PlanServes(p, installation)
}

// served reports whether the read-back of station add lists the installation.
func served(raw json.RawMessage, installation int64) bool {
	var o struct {
		Result struct {
			Installations []int64 `json:"installations"`
		} `json:"result"`
	}
	return json.Unmarshal(raw, &o) == nil && slices.Contains(o.Result.Installations, installation)
}

// upgrade first upgrades the gh extension, so that a Release moves to its
// newest pinned image, then runs gh nibfin upgrade of the new version. A plan
// only shows what gh would upgrade and the current version's preview.
func (c command) upgrade(ctx context.Context, r *Relay, apply bool) Result {
	ext := []string{r.GH, "extension", "upgrade", "nibfin"}
	if !apply {
		ext = append(ext, "--dry-run")
	}
	run, err := r.Exec(ctx, ext)
	if err != nil {
		return Result{State: StateFailed, Code: CodeExtensionUpgrade, Message: "cannot run gh extension upgrade: " + err.Error()}
	}
	if run.Exit != 0 {
		return Result{State: StateFailed, Code: CodeExtensionUpgrade, Message: run.Tail}
	}
	res := c.finish(ctx, r, apply, []string{"upgrade"})
	if len(res.Output) > 0 {
		res.Output, _ = json.Marshal(map[string]json.RawMessage{"extension": mustJSON(firstLine(run.Tail)), "upgrade": res.Output})
	}
	if !apply && res.State == StateDone && res.Message == "" {
		res.Message = "this preview is from the current version; after the extension upgrade the new version plans again"
	}
	return res
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// firstLine is gh's first non-empty line.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return trimEnd(l, 512)
		}
	}
	return ""
}

func trimEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
