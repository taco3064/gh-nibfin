package runners

import (
	"fmt"
	"regexp"
	"strings"
)

// The MCP command relay of a station (Proposal R14.15): a systemd user path
// unit that watches NIBFIN_HOST_DIR/commands with inotify and a user service
// that runs the commands nibfin-host writes there through gh nibfin. These
// are its names and unit files; internal/relay is what the service runs.

// RelayName is the stem of the relay's two units and of its binary: one per
// instance.
func RelayName(user int64) string { return "nibfin-relay-" + HostKey(user) }

// RelayPathUnit is the relay's path unit.
func RelayPathUnit(user int64) string { return RelayName(user) + ".path" }

// RelayServiceUnit is the relay's service unit.
func RelayServiceUnit(user int64) string { return RelayName(user) + ".service" }

// RelayVersionPattern is what nibfin-host accepts as the version in
// commands/runner.json.
var RelayVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)

// RelayEnv is one variable the relay's service gets.
type RelayEnv struct{ Name, Value string }

// RelaySpec is what the relay's units are built from.
type RelaySpec struct {
	User int64
	// Binary is the relay's own copy of gh-nibfin, which the service runs.
	Binary string
	// GH is the absolute path of gh, which the relay runs gh nibfin through.
	GH string
	// Commands is NIBFIN_HOST_DIR/commands.
	Commands string
	// Env are the optional variables to set; each value must be safe in a
	// unit file, or it is left out by the caller.
	Env []RelayEnv
}

// UnitSafe reports whether v can stand in a unit file line as it is.
func UnitSafe(v string) bool { return unitSafe.MatchString(v) && !strings.Contains(v, "%") }

// RelayUnits are the relay's path unit and service unit files. A value that a
// unit file cannot hold is refused.
func RelayUnits(s RelaySpec) (path, service string, err error) {
	vals := []string{s.Binary, s.GH, s.Commands}
	for _, e := range s.Env {
		vals = append(vals, e.Value)
		if e.Name == "" || strings.ContainsAny(e.Name, "= \n%") {
			return "", "", fmt.Errorf("%q is not a variable name", e.Name)
		}
	}
	for _, v := range vals {
		if !UnitSafe(v) {
			return "", "", fmt.Errorf("%q has characters a unit file cannot hold", v)
		}
	}
	desc := fmt.Sprintf("Nibfin MCP command relay of station %s", HostKey(s.User))
	// PathChanged fires when a file in the directory was written and closed;
	// it does not fire at start, which the service's own [Install] covers.
	path = "[Unit]\nDescription=" + desc + "\n\n" +
		"[Path]\nPathChanged=" + s.Commands + "\nMakeDirectory=yes\nDirectoryMode=0700\n\n" +
		"[Install]\nWantedBy=default.target\n"
	// The relay's own result files and nibfin-host's deletions fire the path
	// unit again, so the start rate limit is off; a run with nothing to do
	// writes nothing and ends the cycle. There is no Restart=.
	service = "[Unit]\nDescription=" + desc + "\nStartLimitIntervalSec=0\n\n" +
		"[Service]\nType=exec\nExecStart=" + s.Binary + " relay --user " + fmt.Sprint(s.User) + "\n" +
		"Environment=GH_PATH=" + s.GH + "\n"
	for _, e := range s.Env {
		service += "Environment=" + e.Name + "=" + e.Value + "\n"
	}
	service += "\n[Install]\nWantedBy=default.target\n"
	return path, service, nil
}
