package op

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The MCP command relay of a station (Proposal R14.15, R5.20): station add
// and upgrade install it on a Linux host and station remove removes it with
// the last provider. It is a systemd user path unit that watches
// NIBFIN_HOST_DIR/commands with inotify (no polling) and a user service that
// runs the fixed gh nibfin commands MCP sends from the station's owner; the
// service runs internal/relay.

// idRelay is the item of the relay in station add, upgrade and station
// remove.
const idRelay = "relay"

// RelayVersion is the gh-nibfin version written into commands/runner.json;
// internal/cmd sets it. A build from source has none and writes development.
var RelayVersion string

// relayLookPath finds gh in PATH; tests replace it.
var relayLookPath = exec.LookPath

// relayExecutable is the running gh-nibfin, which the relay's binary copies;
// tests replace it.
var relayExecutable = os.Executable

// The relay's scripts. $1 is the instance key.
const (
	// nfRelayReadScript prints the relay's state: each unit file and
	// commands/runner.json as base64 (or -), whether the path unit is enabled
	// and active, and the sha256 of the relay's binary (or -).
	nfRelayReadScript = `c="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
d="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin"
p() {
  printf '%s ' "$1"
  if [ -f "$2" ]; then base64 < "$2" | tr -d '\n'; echo; else echo -; fi
}
p path "$c/nibfin-relay-$1.path"
p service "$c/nibfin-relay-$1.service"
p version "$d/host/$1/commands/runner.json"
printf 'enabled %s\n' "$(systemctl --user is-enabled "nibfin-relay-$1.path" 2>/dev/null || true)"
printf 'active %s\n' "$(systemctl --user is-active "nibfin-relay-$1.path" 2>/dev/null || true)"
f="$d/relay/gh-nibfin-$1"
if [ -f "$f" ]; then printf 'sha %s\n' "$(sha256sum < "$f" | cut -d' ' -f1)"; else echo 'sha -'; fi
`
	// nfRelayInstallScript copies the binary $2 to the relay's own place,
	// writes the path unit $3 and the service unit $4 (base64), each
	// through a temporary file and a rename, enables both units, restarts
	// the path unit and starts the service without waiting, which runs a
	// request left from before. It never stops or restarts the service: the
	// relay may be what runs this station add or upgrade.
	nfRelayInstallScript = `set -e
umask 077
c="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
d="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/relay"
mkdir -p "$c" "$d"
cp "$2" "$d/gh-nibfin-$1.tmp"
chmod 700 "$d/gh-nibfin-$1.tmp"
mv -f "$d/gh-nibfin-$1.tmp" "$d/gh-nibfin-$1"
printf '%s' "$3" | base64 -d > "$c/nibfin-relay-$1.path.tmp"
mv -f "$c/nibfin-relay-$1.path.tmp" "$c/nibfin-relay-$1.path"
printf '%s' "$4" | base64 -d > "$c/nibfin-relay-$1.service.tmp"
mv -f "$c/nibfin-relay-$1.service.tmp" "$c/nibfin-relay-$1.service"
systemctl --user daemon-reload
systemctl --user enable "nibfin-relay-$1.service" "nibfin-relay-$1.path"
systemctl --user restart "nibfin-relay-$1.path"
systemctl --user start --no-block "nibfin-relay-$1.service"
`
	// nfRelayRemoveScript disables the path unit and stops it, disables the
	// service without stopping it (the relay may be what runs this removal)
	// and removes both unit files, the relay's binary and
	// commands/runner.json.
	nfRelayRemoveScript = `set -e
c="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
d="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin"
if [ -f "$c/nibfin-relay-$1.path" ]; then systemctl --user disable --now "nibfin-relay-$1.path"; fi
if [ -f "$c/nibfin-relay-$1.service" ]; then systemctl --user disable "nibfin-relay-$1.service"; fi
rm -f "$c/nibfin-relay-$1.path" "$c/nibfin-relay-$1.service" "$d/relay/gh-nibfin-$1" "$d/host/$1/commands/runner.json"
systemctl --user daemon-reload
`
)

// relayState is what nfRelayReadScript printed.
type relayState struct {
	path, service, runner string
	// has says which of the files exist.
	hasPath, hasService, hasRunner bool
	enabled, active, sha           string
}

// left reports whether anything of the relay is on the host.
func (s relayState) left() bool {
	return s.hasPath || s.hasService || s.hasRunner || s.sha != "" || s.enabled == "enabled"
}

// readRelay reads the relay of the instance. Output that is not the script's
// reads as no relay.
func (n *nfHost) readRelay(ctx context.Context) (relayState, error) {
	out, _, err := hostScript(ctx, n.h, CodeStationInstallFailed, "read the MCP command relay of "+runners.HostName(n.user), nfRelayReadScript, nil, "", n.uid())
	if err != nil {
		return relayState{}, err
	}
	return parseRelay(out), nil
}

func parseRelay(out string) relayState {
	var s relayState
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		v = strings.TrimSpace(v)
		file := func() (string, bool) {
			if v == "" || v == "-" {
				return "", false
			}
			b, err := base64.StdEncoding.DecodeString(v)
			return string(b), err == nil
		}
		switch k {
		case "path":
			s.path, s.hasPath = file()
		case "service":
			s.service, s.hasService = file()
		case "version":
			s.runner, s.hasRunner = file()
		case "enabled":
			s.enabled = v
		case "active":
			s.active = v
		case "sha":
			if v != "-" {
				s.sha = v
			}
		}
	}
	return s
}

// relayPlan is the item of the relay that Plan decided and Apply uses.
type relayPlan struct {
	// on is false where no relay applies (not a Linux host) or it cannot be
	// installed, with the reason in notes.
	on    bool
	notes []string
	step  Step

	exe           string
	path, service string
	runner        []byte
	// runnerChanged is true when commands/runner.json changes, so
	// nibfin-host has to start again to declare the relay.
	runnerChanged bool
}

// steps are the items of the relay.
func (r relayPlan) steps() []Step {
	if !r.on {
		return nil
	}
	return []Step{r.step}
}

// relayGH is the absolute path of gh: the one gh gave this process, else the
// one found in PATH.
func relayGH() (string, error) {
	if p := os.Getenv("GH_PATH"); filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	p, err := relayLookPath("gh")
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

// relayEnv are the variables the relay's service takes from this process,
// when set and safe in a unit file. No other variable is copied, and no
// credential ever.
func relayEnv() []runners.RelayEnv {
	var env []runners.RelayEnv
	for _, name := range []string{"PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "GH_CONFIG_DIR"} {
		if v := os.Getenv(name); v != "" && runners.UnitSafe(v) {
			env = append(env, runners.RelayEnv{Name: name, Value: v})
		}
	}
	if p := profile.Name(); p != "" {
		env = append(env, runners.RelayEnv{Name: profile.Env, Value: p})
	}
	return env
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func relayRunnerJSON() []byte {
	v := RelayVersion
	if !runners.RelayVersionPattern.MatchString(v) {
		v = "development"
	}
	// starts declares that this relay writes a start file for each command
	// it runs, so nibfin-host can tell a running command from one that was
	// not picked up.
	b, _ := json.Marshal(struct {
		Version string `json:"version"`
		Starts  bool   `json:"starts"`
	}{v, true})
	return append(b, '\n')
}

// planRelay plans the relay's item. It reads only. A host that is not a
// Linux host with a systemd user manager of its own gets none.
func (n *nfHost) planRelay(ctx context.Context) (relayPlan, error) {
	if !n.h.Local() {
		return relayPlan{}, nil
	}
	skip := func(why string) (relayPlan, error) {
		return relayPlan{notes: []string{"The MCP command relay is not installed: " + why + "."}}, nil
	}
	exe, err := relayExecutable()
	if err != nil {
		return skip("cannot find this gh-nibfin: " + err.Error())
	}
	exe, _ = filepath.Abs(exe)
	gh, err := relayGH()
	if err != nil {
		return skip("cannot find gh: " + err.Error())
	}
	key := n.uid()
	bin := path.Join(path.Dir(n.inv.Dir), "relay", "gh-nibfin-"+key)
	pathUnit, service, err := runners.RelayUnits(runners.RelaySpec{User: n.user, Binary: bin, GH: gh, Commands: n.dir() + "/commands", Env: relayEnv()})
	if err != nil {
		return skip(err.Error())
	}
	sum, err := fileSHA(exe)
	if err != nil {
		return skip("cannot read this gh-nibfin: " + err.Error())
	}
	Checking(ctx, "MCP command relay")
	st, err := n.readRelay(ctx)
	if err != nil {
		return relayPlan{}, err
	}
	runner := relayRunnerJSON()
	r := relayPlan{on: true, exe: exe, path: pathUnit, service: service, runner: runner}
	r.runnerChanged = !st.hasRunner || st.runner != string(runner)
	same := st.path == pathUnit && st.service == service && st.hasPath && st.hasService && st.sha == sum && !r.runnerChanged
	live := st.enabled == "enabled" && st.active == "active"
	current := "absent"
	switch {
	case !st.left():
	case !same:
		current = "outdated"
	case !live:
		current = "current, not enabled or active"
	default:
		current = "current"
	}
	r.step = Step{ID: idRelay, Action: "install MCP command relay", Target: runners.RelayPathUnit(n.user) + ", " + runners.RelayServiceUnit(n.user),
		Detail:  "watches " + n.dir() + "/commands with a systemd path unit (no polling) and runs only the fixed gh nibfin commands MCP sends from the station's owner; nibfin-host starts again to declare it",
		Current: current, Next: "current", NoChange: same && live}
	return r, nil
}

// apply installs the relay: its files and units, then commands/runner.json,
// which nibfin-host reads when it starts.
func (r relayPlan) apply(ctx context.Context, n *nfHost) error {
	enc := base64.StdEncoding.EncodeToString
	if _, err := n.script(ctx, CodeStationInstallFailed, "install the MCP command relay of "+runners.HostName(n.user), nfRelayInstallScript, nil, "", r.exe, enc([]byte(r.path)), enc([]byte(r.service))); err != nil {
		return err
	}
	return n.write(ctx, CodeStationInstallFailed, "commands/runner.json", r.runner, "")
}

// readBack checks the relay's files, the path unit and runner.json against
// what Plan built.
func (r relayPlan) readBack(ctx context.Context, n *nfHost, checks *Checks) (bool, error) {
	if !r.on {
		return true, nil
	}
	st, err := n.readRelay(ctx)
	if err != nil {
		return false, err
	}
	sum, _ := fileSHA(r.exe)
	state, ok := "current, active", true
	switch {
	case !st.hasPath || !st.hasService || st.path != r.path || st.service != r.service || st.sha != sum:
		state, ok = "absent or different", false
	case !st.hasRunner || st.runner != string(r.runner):
		state, ok = "runner.json absent or different", false
	case st.enabled != "enabled" || st.active != "active":
		state, ok = "path unit "+orUnknown(st.active), false
	}
	checks.Set(r.step, ok, state, "the MCP command relay is "+state)
	return ok, nil
}

// removeRelay removes the relay's units, binary and commands/runner.json.
func (n *nfHost) removeRelay(ctx context.Context) error {
	_, err := n.script(ctx, CodeStationRemoveFailed, "remove the MCP command relay of "+runners.HostName(n.user), nfRelayRemoveScript, nil, "")
	return err
}

// relayRemoveStep is the item that removes the relay at the last provider.
func (n *nfHost) relayRemoveStep(st relayState) Step {
	return Step{ID: idRelay, Action: "remove MCP command relay", Target: runners.RelayPathUnit(n.user) + ", " + runners.RelayServiceUnit(n.user),
		Detail:  "its units, binary and commands/runner.json; a relay that runs this removal finishes it",
		Current: presence(st.left()), Next: "absent", NoChange: !st.left()}
}
