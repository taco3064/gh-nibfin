package op

import (
	"context"
	"strconv"
)

// Nibfin is how the nibfin-host operations reach what internal/setup knows:
// the current gh user, the shared Nibfin Worker, and the latest attested
// image. op cannot import setup, appauth or image (all import op), so
// internal/cmd sets Nibfin; without it station add, station remove and login
// stop with invalid_argument.
var Nibfin NibfinSide

// AuthIO is how an authorization of the Nibfin App reaches the person. The
// zero value reaches nobody: a needed authorization is then ErrAuthNeeded,
// which is what every Plan passes.
type AuthIO struct {
	Terminal *Terminal
	Interact Interactor
}

// Installation is one installation of the Nibfin App that the user has a
// registered repository or a host in.
type Installation struct {
	ID    int64
	Login string
	// Type is User or Organization.
	Type string
	// Repos are the repositories the user registered in it.
	Repos []string
}

// NibfinSide is set by internal/cmd; tests replace it. Worker calls with a
// user token authorize with the Nibfin App through io; no host key or
// registration code is ever logged or returned in an error.
type NibfinSide interface {
	// Caller reads the current gh user.
	Caller(ctx context.Context) (Caller, error)
	// Image is the latest attested Nibfin image, pinned to its digest.
	Image(ctx context.Context) (string, error)
	// WorkerURL is the shared Worker's origin, which is built in.
	WorkerURL() string
	// Installations are the installations of the user.
	Installations(ctx context.Context, io AuthIO) ([]Installation, error)
	// RegisterHost registers the host name for the user in the installation
	// and returns its new host key; the key the host had there stops working.
	RegisterHost(ctx context.Context, io AuthIO, installation int64, name string) (string, error)
	// RegisterHostWithCode registers the host name with a one-time
	// registration code of the installation's admin. It is sent once.
	RegisterHostWithCode(ctx context.Context, installation int64, name, code string) (string, error)
	// KeyValid reports whether the Worker accepts the installation's key.
	KeyValid(ctx context.Context, installation int64, key string) (bool, error)
	// RevokeSelf revokes the installation's key; a key the Worker no longer
	// knows counts as revoked.
	RevokeSelf(ctx context.Context, installation int64, key string) error
}

// Caller is the current gh user. For a registration code with named
// repositories it is the admin who created the code, known only by id.
type Caller struct {
	Login string
	ID    int64
}

// name is how a message names the caller.
func (c Caller) name() string {
	if c.Login != "" {
		return c.Login
	}
	return "GitHub user " + strconv.FormatInt(c.ID, 10)
}
