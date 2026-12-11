package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cli/go-gh/v2/pkg/prompter"
	"github.com/cli/go-gh/v2/pkg/term"
	"github.com/spf13/cobra"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// repoResolver turns the -R value into HOST/OWNER/REPO. An empty value means
// the current directory's repository. Tests replace it.
var repoResolver = op.ResolveRepo

// addRepoFlag adds -R, --repo, which fills the plan request field repo.
func addRepoFlag(c *cobra.Command, v *string) {
	c.Flags().StringVarP(v, "repo", "R", "", "target repository as [HOST/]OWNER/REPO (default: the current directory's repository)")
	declareParam(c, "repo", "repo")
}

// addYesFlag adds --yes.
func addYesFlag(c *cobra.Command, v *bool) {
	c.Flags().BoolVar(v, "yes", false, "apply the plan without asking to confirm")
}

// addJSONFlag adds --json.
func addJSONFlag(c *cobra.Command, v *bool) {
	c.Flags().BoolVar(v, "json", false, "print the result as JSON")
}

// confirmer is the CLI Confirmer: --yes accepts, a terminal stdin is asked,
// anything else shows the plan on stderr and fails without waiting.
type confirmer struct {
	yes    bool
	stdin  io.Reader
	stderr io.Writer
}

func (c confirmer) Confirm(p op.Plan) (bool, error) {
	if c.yes {
		return true, nil
	}
	in, inOK := c.stdin.(*os.File)
	errOut, errOK := c.stderr.(*os.File)
	if !inOK || !errOK || !term.IsTerminal(in) {
		// A caller without a terminal sees what it is asked to confirm.
		writePlan(c.stderr, p)
		return false, op.WithPlan(op.Errorf(op.CodeConfirmationRequired, "%s needs confirmation; rerun with --yes", p.Operation), p)
	}
	writePlan(errOut, p)
	return prompter.New(in, errOut, errOut).Confirm("Apply this plan?", false)
}

// terminal returns the TTY to attach a login to, or nil when stdin or stdout
// is not a terminal.
func terminal(stdin io.Reader, stdout, stderr io.Writer) *op.Terminal {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	if !inOK || !outOK || !term.IsTerminal(in) || !term.IsTerminal(out) {
		return nil
	}
	errOut, ok := stderr.(*os.File)
	if !ok {
		errOut = out
	}
	return &op.Terminal{In: in, Out: out, Err: errOut}
}

// loginIO picks how a provider login talks to the user: the TTY when on a
// terminal, otherwise structured steps on stderr and a code from stdin.
func loginIO(stdin io.Reader, stdout, stderr io.Writer) (*op.Terminal, op.Interactor) {
	if t := terminal(stdin, stdout, stderr); t != nil {
		return t, nil
	}
	return nil, &interactor{in: bufio.NewReader(stdin), out: stderr}
}

// plannedOp remembers whether the operation's plan was computed without an
// error, so a failure before that carries no plan.
type plannedOp struct {
	op.Operation
	ok bool
}

func (o *plannedOp) Plan(ctx context.Context) (op.Plan, error) {
	p, err := o.Operation.Plan(ctx)
	o.ok = err == nil
	return p, err
}

// ReadBackAfterApplyError passes on the wrapped operation's answer, so a read
// back after a failed apply still happens.
func (o *plannedOp) ReadBackAfterApplyError() bool {
	rb, ok := o.Operation.(op.ReadsBackAfterApplyError)
	return ok && rb.ReadBackAfterApplyError()
}

// quietTerminal sends a login terminal's output to stderr when the command
// prints JSON, so stdout holds only the one object.
func quietTerminal(t *op.Terminal, asJSON bool) {
	if t != nil && asJSON && t.Err != nil {
		t.Out = t.Err
	}
}

// interactor is the CLI side of a structured login: steps go to stderr and
// a pasted code is read from stdin.
type interactor struct {
	in  *bufio.Reader
	out io.Writer
}

func (i *interactor) Step(s op.LoginStep) {
	switch s.Kind {
	case op.StepOpenURL:
		// setup's GitHub page carries what to do there; a provider login's
		// URL needs no words.
		if s.Provider == "github" && s.Message != "" {
			fmt.Fprintln(i.out, s.Message)
		}
		fmt.Fprintf(i.out, "open %s\n", s.URL)
	case op.StepDeviceCode:
		fmt.Fprintf(i.out, "enter code %s\n", s.Code)
	case op.StepCodeRequested:
		fmt.Fprint(i.out, "paste the code shown in your browser: ")
	}
}

func (i *interactor) Code(context.Context) (string, error) {
	line, err := i.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", op.Errorf(op.CodeCancelled, "login cancelled: no code was entered")
	}
	return strings.TrimSpace(line), nil
}
