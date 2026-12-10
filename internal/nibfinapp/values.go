// Package nibfinapp is the shared Nibfin App and Worker that the Owner runs:
// the Worker URL, App slug and client id built into gh nibfin, and the client
// of the Worker (Proposal R1.1, R2.11, R5.80).
//
// There are two sets of values: production, and staging for a test profile.
// Only the profile's environment variable chooses between them; no command
// option or setting overrides them (R8.30, R8.31).
package nibfinapp

import (
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// Values are the Nibfin App and Worker gh nibfin works with. None of them is
// a secret.
type Values struct {
	WorkerURL string
	AppSlug   string
	// ClientID is the App's client id, which the device flow and the token
	// refresh need; they need no client secret.
	ClientID string
}

var (
	production = Values{
		WorkerURL: "https://nibfin-worker.tabacotaco.workers.dev",
		AppSlug:   "nibfin",
		ClientID:  "Iv23liF4sfxzuBJwtGru",
	}
	staging = Values{
		WorkerURL: "https://nibfin-worker-staging.june-shoal.workers.dev",
		AppSlug:   "nibfin-staging",
		ClientID:  "Iv23likNwY8F0czSQXUJ",
	}
)

// Current is production without a profile and staging with one.
func Current() Values {
	if profile.Name() != "" {
		return staging
	}
	return production
}

// InstallURL is the App's install page.
func InstallURL() string {
	return "https://github.com/apps/" + Current().AppSlug + "/installations/new"
}

// NotMoved stops a command whose Worker calls do not work with the shared
// Worker yet; what names the command. It is returned before any write.
func NotMoved(what string) error {
	return op.Errorf(op.CodeWorkerMissing, "%s does not work with the shared Nibfin Worker in this build yet; it moves in the next release. gh nibfin setup installs the Nibfin App now.", what)
}
