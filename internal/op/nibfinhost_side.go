package op

import "context"

// NibfinSide is how the nibfin-host operations reach what internal/setup
// knows: the current gh user and their setup, their Nibfin Worker, and the
// latest attested image. op cannot import setup or image (both import op),
// so internal/cmd sets Nibfin; without it runner add, runner remove and
// login stop with invalid_argument.
var Nibfin NibfinSide

// NibfinSide is set by internal/cmd; tests replace it.
type NibfinSide interface {
	// Caller reads the current gh user and whether setup has run for them
	// (their own Nibfin App exists).
	Caller(ctx context.Context) (Caller, error)
	// Worker finds the Worker a host registers with (see WorkerQuery).
	Worker(ctx context.Context, q WorkerQuery) (HostWorker, error)
	// HostingWorker is the Worker at url that a hosting operator registers
	// this host with by a registration code. url must be a Nibfin Worker
	// URL; the gh token is never sent to it.
	HostingWorker(url string) (HostingWorker, error)
	// Image is the latest attested Nibfin image, pinned to its digest.
	Image(ctx context.Context) (string, error)
}

// Caller is the current gh user.
type Caller struct {
	Login string
	ID    int64
	// SetupAccount is true when setup has run for the user.
	SetupAccount bool
	// AppName is the default name of the user's App, which SetupAccount
	// is told by.
	AppName string
}

// WorkerQuery says which Worker a host uses.
type WorkerQuery struct {
	// Org is runner add --org: the organization's Worker, which the caller
	// must be an active member of.
	Org string
	// URL is runner add --worker, given with Org by a member who cannot
	// read the admin's gist record.
	URL string
	// Saved is the Worker in this host's settings.json, "" when none.
	Saved string
}

// HostWorker is one Nibfin Worker as a host sees it. The host key is never
// logged or returned in an error.
type HostWorker interface {
	// URL is the Worker's origin.
	URL() string
	// CheckIn registers the host name for the current gh user and returns
	// its new host key; the key the host had before stops working.
	CheckIn(ctx context.Context, name string) (string, error)
	// KeyValid reports whether the Worker accepts key.
	KeyValid(ctx context.Context, key string) (bool, error)
	// Revoke revokes key; a key the Worker no longer knows counts as
	// revoked.
	Revoke(ctx context.Context, key string) error
}

// HostingWorker is a customer's Nibfin Worker as a hosting operator's host
// sees it. The code and the host key are never logged or returned in an
// error.
type HostingWorker interface {
	// URL is the Worker's origin.
	URL() string
	// OwnerID is the id of the account or organization the URL names.
	OwnerID() int64
	// CheckInWithCode registers the host name with a one-time registration
	// code and returns the host key. It is sent once.
	CheckInWithCode(ctx context.Context, name, code string) (string, error)
	// KeyValid reports whether the Worker accepts key.
	KeyValid(ctx context.Context, key string) (bool, error)
}
