// Package relay runs the commands MCP relays to a station's host (Proposal
// R14.15, R5.20). nibfin-host writes each request to NIBFIN_HOST_DIR/commands/
// <id>.json; a systemd path unit starts the hidden "gh nibfin relay"
// subcommand, which runs the fixed gh nibfin commands of one request at a time.
// Beside the request it writes <id>.started.json just before it runs them and
// <id>.result.json when they end. The relay never prompts, never reads stdin,
// never deletes a request and runs nothing for another gh account than the
// station's owner.
package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The result states nibfin-core accepts, and the limits of its file contract
// (nibfin-core src/host/README.md, "Commands from MCP").
const (
	StateDone        = "done"
	StateRefused     = "refused"
	StateFailed      = "failed"
	StateAuthNeeded  = "auth_needed"
	StateLoginNeeded = "login_needed"

	maxRequest = 64 << 10
	maxResult  = 64 << 10
	// maxAge is how long the Worker keeps a command; a request older than
	// that is refused, as nobody could see the result of a late apply.
	maxAge = 24 * time.Hour
)

// Codes of the results the relay itself makes.
const (
	CodeInvalidArgument   = "invalid_argument"
	CodeExpired           = "expired"
	CodeNotStationOwner   = "not_station_owner"
	CodeNotServed         = "installation_not_served"
	CodeExtensionUpgrade  = "extension_upgrade_failed"
	CodeRelayFailed       = "relay_failed"
	CodeAuthUnavailable   = op.CodeAuthUnavailable
	CodeNoStations        = op.CodeNoStations
	loginCommand          = "gh auth login"
	authorizeCommand      = "gh nibfin setup"
	requestNameExpression = `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
)

var requestName = regexp.MustCompile(requestNameExpression)

// Result is the content of <id>.result.json. It never holds a credential.
type Result struct {
	State   string          `json:"state"`
	Command string          `json:"command,omitempty"`
	Output  json.RawMessage `json:"output,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
}

// Run is one child process: its argv, and what it printed.
type Run struct {
	Stdout []byte
	// Tail is the end of its combined output, for gh extension upgrade.
	Tail string
	Exit int
}

// Relay is one instance's relay.
type Relay struct {
	// User is the station owner's GitHub user id.
	User int64
	// Dir is NIBFIN_HOST_DIR; requests are in Dir/commands.
	Dir string
	// GH is the absolute path of gh.
	GH string
	// Owner reads the gh account in use (setup.OwnerCheck): an error with
	// the code auth_unavailable is a login that cannot be used, any other
	// error is a failure that says nothing about the login.
	Owner func(ctx context.Context) (login string, id int64, err error)
	// Exec runs argv with no shell and no stdin. Tests replace it.
	Exec func(ctx context.Context, argv []string) (Run, error)
	// Now is the clock; tests replace it.
	Now func() time.Time
	// Log takes what goes wrong without ending the run; tests replace it.
	Log io.Writer
}

// New is a relay that runs real processes.
func New(user int64, dir, gh string, owner func(context.Context) (string, int64, error)) *Relay {
	return &Relay{User: user, Dir: dir, GH: gh, Owner: owner, Exec: execChild, Now: time.Now, Log: os.Stderr}
}

// HostDir is NIBFIN_HOST_DIR of the user's instance, as the install scripts
// resolve it.
func HostDir(user int64) (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "nibfin", "host", runners.HostKey(user)), nil
}

func (r *Relay) commands() string { return filepath.Join(r.Dir, "commands") }

// pending are the requests without a result, oldest first.
func (r *Relay) pending() ([]string, error) {
	entries, err := os.ReadDir(r.commands())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	type item struct {
		id string
		at time.Time
	}
	var found []item
	for _, e := range entries {
		name := e.Name()
		if id, ok := strings.CutSuffix(name, ".result.json"); ok {
			done[id] = true
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !requestName.MatchString(id) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		found = append(found, item{id, info.ModTime()})
	}
	sort.Slice(found, func(i, j int) bool {
		if !found[i].at.Equal(found[j].at) {
			return found[i].at.Before(found[j].at)
		}
		return found[i].id < found[j].id
	})
	var ids []string
	for _, f := range found {
		if !done[f.id] {
			ids = append(ids, f.id)
		}
	}
	return ids, nil
}

// Serve handles the requests, then scans again, and returns only when none is
// left. A run with nothing to do reads nothing from GitHub and writes
// nothing, so the path unit's trigger cycle ends by itself.
func (r *Relay) Serve(ctx context.Context) error {
	for {
		ids, err := r.pending()
		if err != nil {
			return err
		}
		if len(ids) == 0 || ctx.Err() != nil {
			return ctx.Err()
		}
		refuse, err := r.ownerRefusal(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var res Result
			if refuse != nil {
				res = *refuse
			} else {
				res = r.handle(ctx, id)
			}
			if err := r.write(id, res); err != nil {
				return err
			}
		}
	}
}

// ownerRefusal checks that gh's current account is the station's owner. It is
// nil when it is; otherwise it is the result every pending request gets.
func (r *Relay) ownerRefusal(ctx context.Context) (*Result, error) {
	login, id, err := r.Owner(ctx)
	switch {
	case err != nil && op.Code(err) == op.CodeAuthUnavailable:
		return &Result{State: StateAuthNeeded, Code: CodeAuthUnavailable, Command: loginCommand, Message: "gh has no login that GitHub accepts: " + err.Error()}, nil
	case err != nil:
		// Not a statement about the login: the user can issue the command again.
		return &Result{State: StateFailed, Code: op.Code(err), Message: err.Error()}, nil
	case id != r.User:
		return &Result{State: StateRefused, Code: CodeNotStationOwner, Message: fmt.Sprintf("gh is logged in as %s (user id %d), not as this station's owner (user id %d); nothing was run and the gh account was not switched", login, id, r.User)}, nil
	}
	return nil, nil
}

// request is <id>.json.
type request struct {
	ID         string          `json:"id"`
	Command    string          `json:"command"`
	Value      json.RawMessage `json:"value"`
	Mode       string          `json:"mode"`
	Connection json.RawMessage `json:"connection"`
}

func refused(code, format string, args ...any) Result {
	return Result{State: StateRefused, Code: code, Message: fmt.Sprintf(format, args...)}
}

// handle reads, validates and runs one request.
func (r *Relay) handle(ctx context.Context, id string) Result {
	file := filepath.Join(r.commands(), id+".json")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return refused(CodeInvalidArgument, "the request %s cannot be read", id)
	}
	f, err := os.Open(file)
	if err != nil {
		return refused(CodeInvalidArgument, "the request %s cannot be read: %v", id, err)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxRequest+1))
	f.Close()
	if err != nil || len(raw) > maxRequest {
		return refused(CodeInvalidArgument, "the request %s is over %d bytes or cannot be read", id, maxRequest)
	}
	var q request
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || dec.More() {
		return refused(CodeInvalidArgument, "the request %s is not the JSON object of a command", id)
	}
	if q.ID != id {
		return refused(CodeInvalidArgument, "the request names the id %q, not its file's %s", q.ID, id)
	}
	if q.Mode != "plan" && q.Mode != "apply" {
		return refused(CodeInvalidArgument, "the mode %q is not plan or apply", q.Mode)
	}
	cmd, err := r.command(q)
	if err != nil {
		return refused(CodeInvalidArgument, "%v", err)
	}
	if r.Now().Sub(info.ModTime()) > maxAge {
		return refused(CodeExpired, "the request is older than 24 hours, which is how long the Nibfin Worker keeps a command; issue it again")
	}
	// Every refusal comes before the start file: a refused command ran
	// nothing.
	if cmd.needsProvider() {
		var ok bool
		if cmd.provider, ok = r.providerFirst(); !ok {
			return refused(CodeNoStations, "this station has no claude provider, so there is no station add to run")
		}
	}
	r.markStarted(id)
	return cmd.run(ctx, r, q.Mode == "apply")
}

// write puts the result in place.
func (r *Relay) write(id string, res Result) error {
	return r.place(id+".result.json", encode(res))
}

// place puts a file of commands/ in place atomically: a temporary file, then a
// rename.
func (r *Relay) place(name string, b []byte) error {
	dir := r.commands()
	tmp := filepath.Join(dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// encode is the result as JSON of at most 64 KiB: an output that would pass
// it is dropped, and the message says how large it was.
func encode(res Result) []byte {
	b, _ := json.Marshal(res)
	if len(b) > maxResult {
		res.Message = trim(res.Message, 2048)
		if n := len(res.Output); n > 0 {
			res.Message = strings.TrimSpace(fmt.Sprintf("%s the output of %d bytes is over the %d bytes a result can hold and is left out", res.Message, n, maxResult))
		}
		res.Output = nil
		b, _ = json.Marshal(res)
	}
	return b
}

// trim keeps the last n bytes of s, on a rune boundary.
func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	for len(s) > 0 && s[0]&0xC0 == 0x80 {
		s = s[1:]
	}
	return s
}

// execChild runs argv: no shell, no stdin, its environment the service's. The
// output is kept up to a bound.
func execChild(ctx context.Context, argv []string) (Run, error) {
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	var out, all bytes.Buffer
	merged := &limited{w: &all, n: 1 << 20}
	c.Stdout = io.MultiWriter(&limited{w: &out, n: 8 << 20}, merged)
	c.Stderr = merged
	err := c.Run()
	run := Run{Stdout: out.Bytes(), Tail: trim(all.String(), 2048)}
	var x *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &x):
		run.Exit = x.ExitCode()
		err = nil
	}
	return run, err
}

// limited keeps the first n bytes written to w.
type limited struct {
	mu sync.Mutex
	w  *bytes.Buffer
	n  int
}

func (l *limited) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if room := l.n - l.w.Len(); room > 0 {
		l.w.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// readSettings reads the station's settings.json.
func readSettings(dir string) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, "settings.json"))
}
