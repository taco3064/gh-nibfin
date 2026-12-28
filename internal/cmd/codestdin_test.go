package cmd

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

const stdinTestCode = "77.42.nibfinreg_SECRETCODE"

// addCapture is station add that records its inputs and reads a login code.
type addCapture struct {
	p     *op.StationAddParams
	login *string
}

func (a addCapture) Plan(ctx context.Context) (op.Plan, error) {
	if a.p.Interact != nil {
		*a.login, _ = a.p.Interact.Code(ctx)
	}
	return op.Plan{Operation: "station add", ReadOnly: true}, nil
}
func (addCapture) Apply(context.Context, op.Plan) error                 { return nil }
func (addCapture) ReadBack(context.Context, op.Plan) (op.Result, error) { return op.Result{}, nil }

func addWithStdin(t *testing.T, stdin string, args ...string) (got op.StationAddParams, login string, exit int, output string) {
	t.Helper()
	old := ops
	t.Cleanup(func() { ops = old })
	ops.StationAdd = func(p op.StationAddParams) op.Operation {
		got = p
		return addCapture{p: &got, login: &login}
	}
	var out bytes.Buffer
	exit = Execute(append([]string{"station", "add", "claude", "--code", "-"}, args...), strings.NewReader(stdin), &out, &out)
	return got, login, exit, out.String()
}

func TestCodeFromStdin(t *testing.T) {
	for name, stdin := range map[string]string{"a line": stdinTestCode + "\n", "no newline": "  " + stdinTestCode, "CRLF": stdinTestCode + "\r\n"} {
		p, _, exit, out := addWithStdin(t, stdin)
		if exit != 0 || p.Code != stdinTestCode || !p.CodeFromStdin || strings.Contains(out, "SECRET") {
			t.Errorf("%s: exit %d, %+v %s", name, exit, p, out)
		}
	}
	// Further lines are not part of the code; the next one is the login's.
	p, login, exit, _ := addWithStdin(t, stdinTestCode+"\nlogin-code\nmore\n")
	if exit != 0 || p.Code != stdinTestCode || login != "login-code" {
		t.Errorf("exit %d, code %q, login %q", exit, p.Code, login)
	}
	p, _, exit, _ = addWithStdin(t, stdinTestCode+"\n", "--no-prompt", "--json", "--yes")
	if command := op.StationAddCommand(p); exit != 0 || !p.NoPrompt || command != "gh nibfin station add claude --code -" {
		t.Errorf("exit %d, command %q", exit, command)
	}
	for _, stdin := range []string{"", "\n", "  \n" + stdinTestCode + "\n"} {
		p, _, exit, out := addWithStdin(t, stdin)
		if exit == 0 || p.Provider != "" || !strings.Contains(out, "invalid_argument: --code - found no code on standard input; give it as one line") {
			t.Errorf("%q: exit %d, %s", stdin, exit, out)
		}
	}
}

// A malformed line stops in the real station add, which does not repeat it.
func TestMalformedCodeFromStdin(t *testing.T) {
	var out bytes.Buffer
	exit := Execute([]string{"station", "add", "claude", "--code", "-", "--json"}, strings.NewReader("77.SECRET.x.y\n"), &out, &out)
	if exit == 0 || !strings.Contains(out.String(), "--code is not <installation id>.<code>") || strings.Contains(out.String(), "SECRET") {
		t.Errorf("exit %d, %s", exit, out.String())
	}
}

func TestCodeFromATerminal(t *testing.T) {
	old := isTerminal
	t.Cleanup(func() { isTerminal = old })
	isTerminal = func(io.Reader) bool { return true }
	p, _, exit, out := addWithStdin(t, stdinTestCode+"\n")
	if exit != 0 || p.Code != stdinTestCode || !strings.Contains(out, "registration code: ") {
		t.Errorf("exit %d, %s", exit, out)
	}
	p, _, exit, out = addWithStdin(t, stdinTestCode+"\n", "--no-prompt")
	if exit == 0 || p.Provider != "" || !strings.Contains(out, "invalid_argument") || strings.Contains(out, "SECRET") {
		t.Errorf("--no-prompt: exit %d, %s", exit, out)
	}
}

func TestStatusLimitedText(t *testing.T) {
	unread := &op.Error{Code: op.CodeAuthUnavailable, Err: errStop}
	r := op.Result{
		"host":        hostReport(),
		"latestImage": status.LatestImage{Ref: digestA},
		"nibfin": status.NibfinReport{Limited: true, Note: "the one note", Host: op.HostPresent, Build: "abc",
			Workers: []status.WorkerReport{{URL: "https://worker.example", Installation: 77, QueueError: unread, StatusError: unread, ReposError: unread}}},
		"userError":   unread,
		"issuesError": unread,
		"repos":       []status.RepoIssues{},
	}
	out, _ := runStatus(t, []string{"status"}, r)
	for _, want := range []string{"Nibfin Worker https://worker.example (build abc)\n", "note: the one note\n", "latest image: sha256:aaaaaaaaaaaa\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Issues", "registered", "auth_unavailable", "installation 77"} {
		if strings.Contains(out, not) {
			t.Errorf("output has %q:\n%s", not, out)
		}
	}
}
