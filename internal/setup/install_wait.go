package setup

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// How often and how long setup waits for the App's installation after it
// opened the install page. Tests shorten them.
var (
	installPoll = 3 * time.Second
	installWait = 15 * time.Minute
)

// waitInstalled waits, after the install page opened, until the Worker reads
// the App back as installed (Proposal R5.80). It reads every installPoll up
// to installWait. A failed read does not end the wait; the next tick tries
// again. On the time limit, or a Ctrl-C on the terminal, it stops waiting and
// returns nil: the install item stays "install page opened" and the read-back
// reports it as not confirmed. Only a cancelled ctx (the Dashboard's request
// ended) is an error.
func (s *setup) waitInstalled(ctx context.Context) error {
	step := s.steps[idInstall]
	limit := waitText(installWait)
	interrupt := ctx
	msg := "waiting for you to install the App (up to " + limit + ")"
	if s.p.Terminal != nil {
		// Only during the wait a Ctrl-C stops the wait instead of the
		// process; stop restores the default, so a second one kills it.
		var stop context.CancelFunc
		interrupt, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		msg = "waiting for you to install the App (up to " + limit + "; Ctrl-C stops waiting)"
	}
	wctx, cancel := context.WithTimeout(interrupt, installWait)
	defer cancel()
	op.Waiting(ctx, step, msg)

	tick := time.NewTicker(installPoll)
	defer tick.Stop()
	var last error
	for {
		in, err := s.installation(wctx, s.io())
		if err == nil && in.Installed {
			s.installSeen(ctx, step, installedState(in))
			return nil
		}
		switch {
		case err == nil:
			last = nil
		case wctx.Err() == nil:
			last = err
		}
		select {
		case <-wctx.Done():
			return s.stopWaiting(ctx, step, interrupt.Err() != nil, limit, last)
		case <-tick.C:
		}
	}
}

// installSeen ends the wait on an installation the Worker reads back.
func (s *setup) installSeen(ctx context.Context, step op.Step, state string) {
	s.outcome = state
	s.io().Report(providerGitHub, op.StepSucceeded, "the Nibfin App is "+state)
	op.Done(ctx, step)
}

// stopWaiting ends a wait that saw no installation: on the time limit, a
// Ctrl-C (interrupted) or a cancelled ctx.
func (s *setup) stopWaiting(ctx context.Context, step op.Step, interrupted bool, limit string, last error) error {
	if ctx.Err() != nil {
		err := op.Errorf(op.CodeCancelled, "setup cancelled while waiting for the Nibfin App to be installed")
		s.io().Report(providerGitHub, op.StepFailed, err.Error())
		op.Failed(ctx, step, err)
		return err
	}
	why := "no installation was seen within " + limit
	if interrupted {
		why = "you stopped waiting before the installation was seen"
	}
	if last != nil {
		why += "; the last read failed: " + last.Error()
		s.notes = append(s.notes, "Setup stopped waiting for the App installation: "+why+".")
	}
	s.io().Report(providerGitHub, op.StepFailed, "the installation is not confirmed: "+why)
	op.Done(ctx, step)
	return nil
}

// waitText is a wait's length for a message, such as "15 minutes".
func waitText(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}
