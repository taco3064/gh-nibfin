// Package profile reads the environment variable that selects a test profile:
// the staging Nibfin App and Worker, and a second set of nibfin-host for the
// same gh account (Proposal R8.30). Every name of that set carries the suffix
// "-<profile>", so the two sets never read or write each other. Without the
// variable, or with it empty, the production App and Worker are used and every
// name is the one it always was.
//
// Only the environment chooses the profile: no command option, help text,
// Dashboard control or public documentation offers it (R8.31).
//
// The package imports nothing from this repository, so every package that
// builds a name can use it.
package profile

import (
	"fmt"
	"os"
	"regexp"
)

// Env is the environment variable that selects the profile.
const Env = "NIBFIN_PROFILE"

// pattern is a profile name: short, and without dashes so that "<id>-<profile>"
// splits in only one way. The characters are safe in URLs, file names, unit
// names and script arguments.
var pattern = regexp.MustCompile(`^[a-z0-9]{1,7}$`)

// Valid reports whether name is a profile name.
func Valid(name string) bool { return pattern.MatchString(name) }

// Name is the selected profile, "" without one. A value that is set is
// returned as it is, never as "", so a caller that skipped Check still never
// works with the set without a profile.
func Name() string { return os.Getenv(Env) }

// Suffix is what the profile adds to a name: "" without one, else
// "-<profile>".
func Suffix() string {
	if n := Name(); n != "" {
		return "-" + n
	}
	return ""
}

// Check refuses a value that is not a profile name. It is neither trimmed nor
// lowercased. Every command runs it before it reads or writes anything.
func Check() error {
	if n := Name(); n != "" && !Valid(n) {
		return fmt.Errorf("%s=%q is not a profile name: use 1 to 7 characters of a-z and 0-9, or unset it", Env, n)
	}
	return nil
}
