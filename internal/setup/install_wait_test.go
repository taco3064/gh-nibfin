package setup

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// githubSteps are the kinds of the GitHub steps an Interactor got.
func (e *env) githubSteps() []string {
	var kinds []string
	for _, s := range e.ia.steps {
		if s.Provider == providerGitHub {
			kinds = append(kinds, s.Kind)
		}
	}
	return kinds
}

// waited reports whether setup showed the install wait as a progress event.
func (e *env) waited() bool {
	for _, ev := range e.events {
		if ev.ID == idInstall && ev.Phase == op.PhaseStarted && strings.Contains(ev.Message, "waiting for you to install the App") {
			return true
		}
	}
	return false
}

func TestInstallWaitTimesOutWithTodaysItem(t *testing.T) {
	e := newEnv(t)
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := items(t, r)
	if c := got[idInstall]; c.Confirmed || c.State != stateInstallOpened ||
		!strings.Contains(c.Reason, "finish installing the App at https://github.com/apps/nibfin-octo/installations/new") ||
		!strings.Contains(c.Reason, "then run gh nibfin setup again") {
		t.Errorf("install = %+v", c)
	}
	if c := got[idRecord]; !c.Confirmed || len(e.gh.gistWrites) == 0 {
		t.Errorf("record = %+v, writes %v", c, e.gh.gistWrites)
	}
	if !e.waited() || e.wk.statusReads < 3 {
		t.Errorf("waited %v, status reads %d", e.waited(), e.wk.statusReads)
	}
	steps := e.githubSteps()
	if !slices.Equal(steps, []string{"open_url", "succeeded", "open_url", "failed"}) {
		t.Errorf("github steps = %v", steps)
	}
	if last := e.ia.steps[len(e.ia.steps)-1]; !strings.Contains(last.Message, "not confirmed") || !strings.Contains(last.Message, "within 30ms") {
		t.Errorf("closing step = %+v", last)
	}
	e.leaks(r, err)
}

func TestInstallWaitSeesSelectedRepositories(t *testing.T) {
	e := newEnv(t)
	installWait = 10 * time.Second
	e.wk.installAs, e.wk.installAfter = "selected", 1
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	last := e.ia.steps[len(e.ia.steps)-1]
	if last.Kind != op.StepSucceeded || !strings.Contains(last.Message, "expects All repositories") || !strings.Contains(last.Message, "https://github.com/settings/installations") {
		t.Errorf("closing step = %+v", last)
	}
	notes, _ := r[op.ResultNotes].([]string)
	if c := items(t, r)[idInstall]; !c.Confirmed || c.State != "installed on selected repositories" || len(notes) != 1 || !strings.Contains(notes[0], "All repositories") {
		t.Errorf("install = %+v, notes %v", c, notes)
	}
}

func TestInstallWaitKeepsGoingAfterAFailedRead(t *testing.T) {
	e := newEnv(t)
	installWait = 10 * time.Second
	e.wk.installAs = "all"
	// The read in create's webhook check is not made; the wait's first two
	// reads fail and the third sees the installation.
	e.wk.statusFails = 2
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if c := items(t, r)[idInstall]; !c.Confirmed || c.State != "installed on all repositories" {
		t.Errorf("install = %+v", c)
	}
	if e.wk.statusReads < 4 {
		t.Errorf("status reads %d", e.wk.statusReads)
	}
}

func TestInstallWaitReportsTheLastFailedRead(t *testing.T) {
	e := newEnv(t)
	e.wk.statusFails = 1 << 20
	_, r, err := e.run(Params{})
	if err == nil {
		t.Fatalf("the read-back passed with a failing Worker: %v", r)
	}
	last := e.ia.steps[len(e.ia.steps)-1]
	if last.Kind != op.StepFailed || !strings.Contains(last.Message, "the last status read failed: HTTP_502") {
		t.Errorf("closing step = %+v", last)
	}
	e.leaks(r, err)
}

func TestCancelWhileWaitingForTheInstall(t *testing.T) {
	e := newEnv(t)
	installWait = 10 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.installed()
	e.app.installed = false
	// The second status read is the wait's first.
	e.wk.onStatus = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	start := time.Now()
	_, _, err := op.Run(ctx, New(Params{Interact: e.ia}), yes{})
	if op.Code(err) != op.CodeCancelled || e.box.removed != 1 || time.Since(start) > 5*time.Second {
		t.Errorf("err %v, removed %d", err, e.box.removed)
	}
	if steps := e.githubSteps(); !slices.Equal(steps, []string{"open_url", "failed"}) {
		t.Errorf("github steps = %v", steps)
	}
	if len(e.gh.gistWrites) != 0 {
		t.Errorf("the unchanged record was written: %v", e.gh.gistWrites)
	}
}

func TestRunAgainWaitsForTheReopenedInstall(t *testing.T) {
	e := newEnv(t)
	installWait = 10 * time.Second
	e.installed()
	e.app.installed = false
	e.wk.installAs, e.wk.installAfter = "all", 1
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !slices.Equal(e.opened, []string{"https://github.com/apps/nibfin-octo/installations/new"}) || !e.waited() {
		t.Errorf("opened %v, waited %v", e.opened, e.waited())
	}
	if c := items(t, r)[idInstall]; !c.Confirmed || c.State != "installed on all repositories" {
		t.Errorf("install = %+v", c)
	}
	if steps := e.githubSteps(); !slices.Equal(steps, []string{"open_url", "succeeded"}) {
		t.Errorf("github steps = %v", steps)
	}
}

func TestInterruptStopsOnlyTheWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an interrupt cannot be sent to the own process on Windows")
	}
	e := newEnv(t)
	installWait = time.Minute
	e.installed()
	e.app.installed = false
	errFile, err := os.Create(filepath.Join(t.TempDir(), "err"))
	if err != nil {
		t.Fatal(err)
	}
	defer errFile.Close()
	// The second status read is the wait's first, after the handler is in
	// place; the interrupt arrives while the wait runs.
	e.wk.onStatus = func(n int) {
		if n == 2 {
			p, _ := os.FindProcess(os.Getpid())
			_ = p.Signal(os.Interrupt)
		}
	}
	start := time.Now()
	_, r, err := e.run(Params{Terminal: &op.Terminal{In: errFile, Out: errFile, Err: errFile}})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if time.Since(start) > 30*time.Second {
		t.Errorf("the interrupt did not stop the wait")
	}
	if c := items(t, r)[idInstall]; c.Confirmed || c.State != stateInstallOpened || !strings.Contains(c.Reason, "run gh nibfin setup again") {
		t.Errorf("install = %+v", c)
	}
	b, _ := os.ReadFile(errFile.Name())
	if !strings.Contains(string(b), "you stopped waiting") {
		t.Errorf("terminal got %q", b)
	}
	var msg string
	for _, ev := range e.events {
		if ev.ID == idInstall && ev.Message != "" {
			msg = ev.Message
		}
	}
	if !strings.Contains(msg, "up to 1 minute; Ctrl-C stops waiting") {
		t.Errorf("wait message %q", msg)
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[time.Duration]string{15 * time.Minute: "15 minutes", time.Minute: "1 minute", 30 * time.Millisecond: "30ms"} {
		if got := waitText(d); got != want {
			t.Errorf("waitText(%v) = %q, want %q", d, got, want)
		}
	}
}
