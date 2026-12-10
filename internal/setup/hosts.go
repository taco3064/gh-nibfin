package setup

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what runner add, runner remove and login need of the Worker
// side (Proposal R5.29, R5.32): the current gh user, the Worker a host
// registers with and the attested image. It implements op.NibfinSide.
// Registering with the shared Worker does not work yet, so both ways to a
// Worker stop before any write.

// latestImage resolves the attested image; tests replace it.
var latestImage = image.Latest

// HostSide implements op.NibfinSide; internal/cmd sets op.Nibfin to it.
type HostSide struct{}

// Caller reads the current gh user.
func (HostSide) Caller(ctx context.Context) (op.Caller, error) {
	gh, err := newGitHub()
	if err != nil {
		return op.Caller{}, err
	}
	login, id, err := ReadUser(ctx, gh)
	if err != nil {
		return op.Caller{}, err
	}
	return op.Caller{Login: login, ID: id}, nil
}

// Image is the latest attested image.
func (HostSide) Image(ctx context.Context) (string, error) { return latestImage(ctx) }

// Worker is the Worker a host registers with.
func (HostSide) Worker(context.Context, op.WorkerQuery) (op.HostWorker, error) {
	return nil, nibfinapp.NotMoved("registering or revoking this host (runner add, or runner remove of the last Runner)")
}

// HostingWorker is the Worker a hosting operator registers this host with by
// a registration code.
func (HostSide) HostingWorker(string) (op.HostingWorker, error) {
	return nil, nibfinapp.NotMoved("runner add --code")
}
