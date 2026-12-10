package setup

import (
	"context"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

func TestHostSide(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	c, err := HostSide{}.Caller(ctx)
	if err != nil || c != (op.Caller{Login: "Octo", ID: userID}) {
		t.Errorf("Caller = %+v, %v", c, err)
	}
	newGitHub = func() (RESTClient, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := (HostSide{}).Caller(ctx); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no login: %v", err)
	}
	old := latestImage
	t.Cleanup(func() { latestImage = old })
	latestImage = func(context.Context) (string, error) { return "image@sha256:a", nil }
	if ref, _ := (HostSide{}).Image(ctx); ref != "image@sha256:a" {
		t.Error(ref)
	}
	// No Worker call has moved to the shared Worker: both stop, and
	// nothing is requested.
	_, workerErr := HostSide{}.Worker(ctx, op.WorkerQuery{Saved: "https://nibfin-42.octo.workers.dev"})
	_, hostingErr := HostSide{}.HostingWorker("https://nibfin-77.acme.workers.dev")
	for _, err := range []error{workerErr, hostingErr} {
		if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "next release") {
			t.Errorf("err = %v", err)
		}
	}
	if len(w.requests) != 0 {
		t.Errorf("requests %v", w.requests)
	}
}
