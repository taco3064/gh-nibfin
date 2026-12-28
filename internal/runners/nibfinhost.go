package runners

// This file is the host-side state of nibfin-host (nibfin-core src/host),
// which runs the agent jobs of a GitHub user on this host. Its settings.json
// holds one count of concurrent jobs that its providers share (the top-level
// slots); the older form gave each provider its own. Each GitHub user id U
// has its own instance, so the hosts of different users never replace each
// other (R5.75):
//
//   - NIBFIN_HOST_DIR, ${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host/U,
//     holds settings.json (written by gh nibfin, read once by nibfin-host at
//     start), host-key (mode 0600, the key the Worker gave the host) and, for
//     each other Worker the host serves, its key in host-keys/<connection id>;
//   - the rootless Podman quadlet
//     ${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd/nibfin-host-U.container
//     gives the systemd user service nibfin-host-U.service, whose container
//     is nibfin-host-U.
//
// A test profile (internal/profile) has a second instance of the same user
// beside it: every U above, except in the user id the settings name, is then
// the instance key U-<profile>.
//
// On Windows and macOS all of it lives inside the podman machine VM.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
)

// HostReadScript reports the nibfin-host layout. Its arguments are the paths
// where a Quadlet generator may be installed. It prints the directories,
// whether a generator exists and the podman.socket state, then one line per
// instance directory (<user id> or <user id>-<profile>): its name,
// settings.json (base64), whether host-key
// exists (never its content), the quadlet file (base64), the service's
// is-active and the image of the running container (base64). One more line,
// "slice", has the unit file of the resource budget slice (base64) and its
// is-active.
const HostReadScript = `d="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host"
q="${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd"
r="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
b() { printf '%s' "$1" | base64 | tr -d '\n'; }
f() { if [ -f "$1" ]; then printf 'b64:'; base64 < "$1" | tr -d '\n'; else printf -- '-'; fi; }
g=0
for x in "$@"; do [ -x "$x" ] && g=1; done
s=$(systemctl --user is-active podman.socket 2>/dev/null | head -n 1 | tr -cd 'a-z-')
printf 'dirs %s %s %s %s %s\n' "$(b "$d")" "$(b "$q")" "$(b "$r")" "$g" "${s:-unknown}"
l=$(systemctl --user is-active nibfin.slice 2>/dev/null | head -n 1 | tr -cd 'a-z-')
printf 'slice %s %s\n' "$(f "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/nibfin.slice")" "${l:-unknown}"
[ -d "$d" ] || exit 0
for h in "$d"/*; do
  [ -d "$h" ] || continue
  n=${h##*/}
  case ${n%%-*} in ''|*[!0-9]*) continue ;; esac
  case $n in *-*) case ${n#*-} in ''|*[!a-z0-9]*) continue ;; esac ;; esac
  k=0
  [ -f "$h/host-key" ] && k=1
  a=$(systemctl --user is-active "nibfin-host-$n.service" 2>/dev/null | head -n 1 | tr -cd 'a-z-')
  i=$(podman container inspect --format '{{.ImageName}}' "nibfin-host-$n" 2>/dev/null | head -n 1)
  printf 'host %s %s %s %s %s %s\n' "$n" "$(f "$h/settings.json")" "$k" "$(f "$q/nibfin-host-$n.container")" "${a:-unknown}" "$(b "$i")"
done
`

// QuadletGenerators are where Podman's Quadlet generator is installed by the
// distributions: the systemd user generator link and the quadlet binary.
var QuadletGenerators = []string{
	"/usr/lib/systemd/user-generators/podman-user-generator",
	"/lib/systemd/user-generators/podman-user-generator",
	"/usr/local/lib/systemd/user-generators/podman-user-generator",
	"/usr/libexec/podman/quadlet",
	"/usr/lib/podman/quadlet",
	"/usr/local/libexec/podman/quadlet",
}

// HostInventory is what HostReadScript found.
type HostInventory struct {
	// Dir holds the instance directories; QuadletDir the quadlet files;
	// RuntimeDir is the user's XDG_RUNTIME_DIR.
	Dir, QuadletDir, RuntimeDir string
	// Quadlet is true when a Quadlet generator is installed.
	Quadlet bool
	// Socket is podman.socket's is-active.
	Socket string
	Hosts  []HostInstance
	// Slice is the resource budget slice that every station of the user
	// shares.
	Slice HostSlice
}

// HostSlice is the user's systemd slice with the resource budget.
type HostSlice struct {
	// Text is its unit file; Present is true when the file exists.
	Text    string
	Present bool
	// Active is the slice's is-active.
	Active string
}

// HostInstance is one nibfin-host on this host: a user's, or the one of a
// test profile of that user.
type HostInstance struct {
	User int64
	// Profile is the profile the instance belongs to, "" without one.
	Profile string
	// Settings is settings.json, nil when absent; SettingsErr says why a
	// present file could not be used.
	Settings    *HostSettings
	SettingsErr string
	// Key is true when host-key exists.
	Key bool
	// Unit is the quadlet file's text; HasUnit is true when it exists.
	Unit    string
	HasUnit bool
	// Active is the service's is-active.
	Active string
	// Image is the image of the running or stopped container, "" when
	// there is none.
	Image string
}

// Running reports whether the service is up.
func (h HostInstance) Running() bool {
	return h.Active == "active" || h.Active == "activating" || h.Active == "reloading"
}

// InstanceKey is the instance's key, as HostKey builds it for the selected profile:
// its directory, unit, service and container carry it.
func (h HostInstance) InstanceKey() string {
	k := strconv.FormatInt(h.User, 10)
	if h.Profile != "" {
		k += "-" + h.Profile
	}
	return k
}

// NeedsAutostart reports whether the instance needs the host's autostart
// entry: it has its unit or concurrent jobs.
func (h HostInstance) NeedsAutostart() bool {
	return h.HasUnit || h.Settings != nil && h.Settings.Count() > 0
}

// Find returns user's instance of the selected profile.
func (inv *HostInventory) Find(user int64) (HostInstance, bool) {
	for _, h := range inv.Hosts {
		if h.User == user && h.Profile == profile.Name() {
			return h, true
		}
	}
	return HostInstance{}, false
}

// HostDir is the NIBFIN_HOST_DIR of user's instance.
func (inv *HostInventory) HostDir(user int64) string {
	return path.Join(inv.Dir, HostKey(user))
}

// SocketPath is the user's Podman API socket, which nibfin-host starts the
// job containers through.
func (inv *HostInventory) SocketPath() string {
	return path.Join(inv.RuntimeDir, "podman", "podman.sock")
}

// HostKey names user's instance of the selected profile: the user id, with
// the profile's suffix when there is one. The instance's directory, unit,
// service and container carry it.
func HostKey(user int64) string { return strconv.FormatInt(user, 10) + profile.Suffix() }

// HostName is the container name and the service name's stem of user's
// instance.
func HostName(user int64) string { return "nibfin-host-" + HostKey(user) }

// HostService is the systemd user service of user's instance.
func HostService(user int64) string { return HostName(user) + ".service" }

// JobLabel is the container label that selects the job containers of user's
// instance and no other's (nibfin-core src/host/README.md): by user without
// a profile, by "<user>.<profile>" with one, whose containers carry no user
// label.
func JobLabel(user int64) string {
	id := strconv.FormatInt(user, 10)
	if p := profile.Name(); p != "" {
		return "io.github.taco3064.nibfin.instance=" + id + "." + p
	}
	return "io.github.taco3064.nibfin.user=" + id
}

// ReadHosts runs HostReadScript.
func ReadHosts(ctx context.Context, sh Shell) (*HostInventory, error) {
	var stdout, stderr bytes.Buffer
	c := sh.Shell(ctx, HostReadScript, QuadletGenerators...)
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return nil, &Error{Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	inv, err := ParseHosts(stdout.String())
	if err != nil {
		return nil, &Error{Err: err}
	}
	return inv, nil
}

// ParseHosts reads HostReadScript's output strictly.
func ParseHosts(out string) (*HostInventory, error) {
	inv := &HostInventory{}
	sawDirs := false
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), " ")
		switch {
		case f[0] == "dirs" && len(f) == 6 && !sawDirs:
			var err error
			for i, p := range []*string{&inv.Dir, &inv.QuadletDir, &inv.RuntimeDir} {
				if *p, err = dirField(f[i+1]); err != nil {
					return nil, err
				}
			}
			inv.Quadlet, inv.Socket, sawDirs = f[4] == "1", f[5], true
		case f[0] == "slice" && len(f) == 3 && sawDirs:
			text, has, err := fileField(f[1])
			if err != nil {
				return nil, errors.New("bad slice field")
			}
			inv.Slice = HostSlice{Text: string(text), Present: has, Active: f[2]}
		case f[0] == "host" && len(f) == 7 && sawDirs:
			if unrelatedDir(f[1]) {
				continue
			}
			h, err := parseInstance(f)
			if err != nil {
				return nil, err
			}
			inv.Hosts = append(inv.Hosts, h)
		default:
			return nil, fmt.Errorf("unexpected line %q", sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !sawDirs {
		return nil, errors.New("no layout line")
	}
	sort.Slice(inv.Hosts, func(i, j int) bool {
		a, b := inv.Hosts[i], inv.Hosts[j]
		return a.User < b.User || a.User == b.User && a.Profile < b.Profile
	})
	return inv, nil
}

// unrelatedDir reports whether the directory name has a dash but is not
// <user id>-<profile>. Such a directory is not a nibfin-host's and is
// skipped, so it never fails the read.
func unrelatedDir(name string) bool {
	id, p, dashed := strings.Cut(name, "-")
	if !dashed {
		return false
	}
	u, err := strconv.ParseInt(id, 10, 64)
	return err != nil || u <= 0 || !profile.Valid(p)
}

func parseInstance(f []string) (HostInstance, error) {
	id, p, _ := strings.Cut(f[1], "-")
	u, err := strconv.ParseInt(id, 10, 64)
	if err != nil || u <= 0 {
		return HostInstance{}, fmt.Errorf("bad nibfin-host user %q", f[1])
	}
	h := HostInstance{User: u, Profile: p, Key: f[3] == "1", Active: f[5]}
	settings, has, err := fileField(f[2])
	if err != nil {
		return h, fmt.Errorf("nibfin-host %d: bad settings field", u)
	}
	if has {
		if h.Settings, err = ParseSettings(settings); err != nil {
			h.Settings, h.SettingsErr = nil, err.Error()
		}
	}
	unit, has, err := fileField(f[4])
	if err != nil {
		return h, fmt.Errorf("nibfin-host %d: bad unit field", u)
	}
	h.Unit, h.HasUnit = string(unit), has
	img, err := base64.StdEncoding.DecodeString(f[6])
	if err != nil {
		return h, fmt.Errorf("nibfin-host %d: bad image field", u)
	}
	h.Image = strings.TrimSpace(string(img))
	return h, nil
}

// fileField decodes "-" (absent) or "b64:<content>".
func fileField(s string) ([]byte, bool, error) {
	if s == "-" {
		return nil, false, nil
	}
	raw, ok := strings.CutPrefix(s, "b64:")
	if !ok {
		return nil, false, errors.New("bad file field")
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	return b, true, err
}

// MaxSlots is the most slots nibfin-host accepts for one provider, and the
// most verification slots.
const MaxSlots = 64

// DefaultVerificationSlots is how many verification slots nibfin-host runs
// when settings.json has no verificationSlots (nibfin-core
// src/host/settings.ts).
const DefaultVerificationSlots = 1

// verificationField is the settings field with the number of verification
// slots, which are apart from the providers' slots (Runners). It is stored
// with the kept fields, so every rewrite of settings.json keeps it.
const verificationField = "verificationSlots"

// VerificationSlots is the stored number of verification slots. set is false
// when the field is absent; ok is false when the stored value is not an
// integer from 0 to MaxSlots, which nibfin-host refuses.
func (s *HostSettings) VerificationSlots() (n int, set, ok bool) {
	raw, set := s.extra[verificationField]
	if !set {
		return 0, false, true
	}
	var v *int
	if json.Unmarshal(raw, &v) != nil || v == nil || *v < 0 || *v > MaxSlots {
		return 0, true, false
	}
	return *v, true, true
}

// SetVerificationSlots sets the number of verification slots.
func (s *HostSettings) SetVerificationSlots(n int) {
	s.Set(verificationField, json.RawMessage(strconv.Itoa(n)))
}

// Provider is one provider's entry in settings.json. Fields gh nibfin does
// not own, model among them, are kept as they are.
type Provider struct {
	Name  string
	Slots int
	extra map[string]json.RawMessage
}

// Model is the provider's model setting, "" when unset.
func (p Provider) Model() string {
	var m string
	_ = json.Unmarshal(p.extra["model"], &m)
	return m
}

// HostSettings is nibfin-host's settings.json. gh nibfin owns worker,
// installation, user, name, image, the station's count of concurrent jobs,
// whether that count is automatic, and the provider list (providers carry slots
// only in an old-form file); every other
// field is kept as it is. The providers keep their order, which is the order
// nibfin-host offers them to the Worker.
type HostSettings struct {
	// Worker and Installation are the default connection: the Worker the
	// host serves and the App installation it is registered in there. Both
	// are empty while the host has no default connection.
	Worker       string
	Installation int64
	User         int64
	Name         string
	Image        string
	Providers    []Provider
	// Jobs is the top-level slots, the one count of concurrent jobs that the
	// providers share; 0 in the older form, where each provider has its own.
	Jobs int
	// JobsAuto says that Jobs follows the resource budget. It is gh nibfin's
	// own field, jobsAuto; nibfin-host ignores it.
	JobsAuto bool
	extra    map[string]json.RawMessage
}

// ParseSettings reads settings.json.
func ParseSettings(raw []byte) (*HostSettings, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("unreadable settings.json: %v", err)
	}
	s := &HostSettings{extra: map[string]json.RawMessage{}}
	for k, v := range top {
		var err error
		switch k {
		case "worker":
			err = json.Unmarshal(v, &s.Worker)
		case "installation":
			err = json.Unmarshal(v, &s.Installation)
		case "user":
			err = json.Unmarshal(v, &s.User)
		case "name":
			err = json.Unmarshal(v, &s.Name)
		case "image":
			err = json.Unmarshal(v, &s.Image)
		case "providers":
			s.Providers, err = parseProviders(v)
		case "slots":
			err = json.Unmarshal(v, &s.Jobs)
		case "jobsAuto":
			err = json.Unmarshal(v, &s.JobsAuto)
		default:
			s.extra[k] = v
		}
		if err != nil {
			return nil, fmt.Errorf("settings.json %s: %v", k, err)
		}
	}
	return s, nil
}

// parseProviders reads the providers object in its order.
func parseProviders(raw json.RawMessage) ([]Provider, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var out []Provider
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, _ := t.(string)
		var fields map[string]json.RawMessage
		if err := dec.Decode(&fields); err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		p := Provider{Name: name, extra: map[string]json.RawMessage{}}
		for k, v := range fields {
			if k == "slots" {
				if err := json.Unmarshal(v, &p.Slots); err != nil {
					return nil, fmt.Errorf("%s slots: %v", name, err)
				}
				continue
			}
			p.extra[k] = v
		}
		out = append(out, p)
	}
	return out, nil
}

// Clone is a copy that can be changed without changing s.
func (s *HostSettings) Clone() *HostSettings {
	c := *s
	c.Providers = make([]Provider, len(s.Providers))
	copy(c.Providers, s.Providers)
	c.extra = maps.Clone(s.extra)
	return &c
}

// instanceField is the settings field that tells apart the job containers of
// two instances of one user (nibfin-core src/host/README.md).
const instanceField = "instance"

// SelectInstance sets the instance field to the selected profile. Without a
// profile the field is neither added nor changed.
func (s *HostSettings) SelectInstance() {
	if p := profile.Name(); p != "" {
		raw, _ := json.Marshal(p)
		s.Set(instanceField, raw)
	}
}

// InstanceSelected reports whether the instance field is what the selected
// profile needs; without a profile any value is.
func (s *HostSettings) InstanceSelected() bool {
	p := profile.Name()
	if p == "" {
		return true
	}
	var v string
	return json.Unmarshal(s.extra[instanceField], &v) == nil && v == p
}

// Slots is provider's own slot count as read from the file, 0 when absent. Only
// an old-form file sets it; the new form carries no provider counts.
func (s *HostSettings) Slots(provider string) int {
	for _, p := range s.Providers {
		if p.Name == provider {
			return p.Slots
		}
	}
	return 0
}

// HasProvider reports whether provider is on the station. The older form
// counts a provider with 0 slots as absent.
func (s *HostSettings) HasProvider(provider string) bool {
	for _, p := range s.Providers {
		if p.Name == provider {
			return s.Jobs > 0 || p.Slots > 0
		}
	}
	return false
}

// ProviderNames are the providers on the station, in their order.
func (s *HostSettings) ProviderNames() []string {
	out := []string{}
	for _, p := range s.Providers {
		if s.Jobs > 0 || p.Slots > 0 {
			out = append(out, p.Name)
		}
	}
	return out
}

// Count is the station's number of concurrent jobs. The older form gives the
// sum of the providers' slots, at most MaxSlots.
func (s *HostSettings) Count() int {
	if s.Jobs > 0 {
		if len(s.Providers) == 0 {
			return 0
		}
		return s.Jobs
	}
	n := 0
	for _, p := range s.Providers {
		n += p.Slots
	}
	return min(n, MaxSlots)
}

// AddProvider appends provider when it is not listed yet.
func (s *HostSettings) AddProvider(provider string) {
	for _, p := range s.Providers {
		if p.Name == provider {
			return
		}
	}
	s.Providers = append(s.Providers, Provider{Name: provider})
}

// RemoveProvider removes provider; with the last one the count goes too.
func (s *HostSettings) RemoveProvider(provider string) {
	s.Providers = slices.DeleteFunc(slices.Clone(s.Providers), func(p Provider) bool { return p.Name == provider })
	if len(s.Providers) == 0 {
		s.Jobs, s.JobsAuto = 0, false
	}
}

// Convert turns the older form into the new one: the count is the sum of the
// providers' slots, at most MaxSlots, providers without slots are left out
// and the order stays. The count is the user's own, so it is not automatic.
func (s *HostSettings) Convert() {
	if s.Jobs > 0 {
		return
	}
	n := s.Count()
	s.Providers = slices.DeleteFunc(slices.Clone(s.Providers), func(p Provider) bool { return p.Slots <= 0 })
	s.Jobs, s.JobsAuto = n, false
}

// Has reports whether the top-level field is set, such as limits.
func (s *HostSettings) Has(field string) bool {
	_, ok := s.extra[field]
	return ok
}

// Set sets a top-level field gh nibfin does not own, such as limits.
func (s *HostSettings) Set(field string, v json.RawMessage) {
	if s.extra == nil {
		s.extra = map[string]json.RawMessage{}
	}
	s.extra[field] = v
}

// Delete removes a top-level field.
func (s *HostSettings) Delete(field string) { delete(s.extra, field) }

// Text is a top-level text field, "" when absent or not a text.
func (s *HostSettings) Text(field string) string {
	var v string
	_ = json.Unmarshal(s.extra[field], &v)
	return v
}

// Flag is a top-level true or false field; set is false when it is absent.
func (s *HostSettings) Flag(field string) (value, set bool) {
	raw, set := s.extra[field]
	_ = json.Unmarshal(raw, &value)
	return value, set
}

// Encode is settings.json: the fields gh nibfin owns first, then the kept
// ones in name order. In the new form the station's one count is the top-level
// slots and no provider entry carries a slots field. In the old form (no
// top-level count) each provider keeps its own slots.
func (s *HostSettings) Encode() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	field := func(k string, v any) {
		raw, _ := json.Marshal(v)
		fmt.Fprintf(&b, "  %q: %s,\n", k, raw)
	}
	if s.Worker != "" {
		field("worker", s.Worker)
	}
	if s.Installation != 0 {
		field("installation", s.Installation)
	}
	field("user", s.User)
	field("name", s.Name)
	field("image", s.Image)
	shared := s.Jobs > 0 && len(s.Providers) > 0
	if shared {
		field("slots", s.Jobs)
		if s.JobsAuto {
			field("jobsAuto", true)
		}
	}
	b.WriteString("  \"providers\": {")
	for i, p := range s.Providers {
		if i > 0 {
			b.WriteString(",")
		}
		fields := map[string]json.RawMessage{}
		for k, v := range p.extra {
			fields[k] = v
		}
		if !shared {
			fields["slots"], _ = json.Marshal(p.Slots)
		}
		raw, _ := json.Marshal(fields)
		name, _ := json.Marshal(p.Name)
		fmt.Fprintf(&b, "\n    %s: %s", name, raw)
	}
	if len(s.Providers) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("}")
	keys := make([]string, 0, len(s.extra))
	for k := range s.extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var compact bytes.Buffer
		if json.Compact(&compact, s.extra[k]) != nil {
			compact.Reset()
			compact.Write(s.extra[k])
		}
		fmt.Fprintf(&b, ",\n  %q: %s", k, compact.Bytes())
	}
	b.WriteString("\n}\n")
	return b.Bytes()
}

// Equal reports whether s and o encode alike.
func (s *HostSettings) Equal(o *HostSettings) bool {
	return s != nil && o != nil && bytes.Equal(s.Encode(), o.Encode())
}

// connectionsField is the settings field with the host's connections to
// other Workers than worker, each with its own host key (nibfin-core
// src/host/README.md). It is stored with the kept fields, so every rewrite of
// settings.json keeps it.
const connectionsField = "connections"

// connectionID is a connection id nibfin-host accepts. It names the key file
// host-keys/<id>, so nothing else is used in a path.
var connectionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// The kinds of a named connection: an own one is another installation of the
// host's user and takes every job; a hosting one, which an absent kind means
// too, serves another account's admin and takes verification jobs only.
const (
	KindOwn     = "own"
	KindHosting = "hosting"
)

// Connection is one named connection of settings.json.
type Connection struct {
	ID           string `json:"id"`
	Kind         string `json:"kind,omitempty"`
	Worker       string `json:"worker"`
	Installation int64  `json:"installation,omitempty"`
	User         int64  `json:"user"`
	// Limited is true when the registration code named repositories, so the
	// connection runs one customer's jobs. It is gh nibfin's own field, as
	// jobsAuto is; nibfin-host ignores it.
	Limited bool `json:"limited,omitempty"`
}

// Own reports whether the connection is another installation of the host's
// own user.
func (c Connection) Own() bool { return c.Kind == KindOwn }

// Stale reports whether the connection names no installation, as one written
// before the shared Worker does; nibfin-host refuses it.
func (c Connection) Stale() bool { return c.Installation <= 0 }

// formerWorkerOrigins maps a former origin of the production Worker to its
// current one. Both reach the same Worker and its data, so a station that
// saved the former origin keeps working without rewriting its settings. The
// table lives here because nibfinapp imports this package.
var formerWorkerOrigins = map[string]string{
	"https://nibfin-worker.tabacotaco.workers.dev": "https://mcp.nibfin.com",
}

// SameWorker reports whether two Worker URLs name one Worker: their origins
// match after normalization (case, a trailing "/" and ":443" are ignored), or
// one is the production Worker's former workers.dev origin and the other is
// its current one.
func SameWorker(a, b string) bool {
	origin := func(s string) string {
		o := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(s), "/"), ":443")
		if cur, ok := formerWorkerOrigins[o]; ok {
			return cur
		}
		return o
	}
	return origin(a) == origin(b)
}

// connectionEntries are the connections as stored, in their order.
func (s *HostSettings) connectionEntries() ([]json.RawMessage, []Connection, error) {
	raw, ok := s.extra[connectionsField]
	if !ok {
		return nil, nil, nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return nil, nil, errors.New("connections: not a list")
	}
	out := make([]Connection, len(entries))
	for i, e := range entries {
		if err := json.Unmarshal(e, &out[i]); err != nil || !connectionID.MatchString(out[i].ID) || out[i].Worker == "" {
			return nil, nil, fmt.Errorf("connections[%d]: not a connection with an id and a worker", i)
		}
	}
	return entries, out, nil
}

// Connections are the named connections, in their order.
func (s *HostSettings) Connections() ([]Connection, error) {
	_, c, err := s.connectionEntries()
	return c, err
}

// AddConnection appends c and leaves every other entry as it is. It refuses
// what would stop nibfin-host: a second connection to one installation of a
// Worker, the default included, an id already used, without regard to case,
// or an own connection of another user than the host's.
func (s *HostSettings) AddConnection(c Connection) error {
	entries, have, err := s.connectionEntries()
	if err != nil {
		return err
	}
	if !connectionID.MatchString(c.ID) {
		return fmt.Errorf("connections: %q is not a connection id", c.ID)
	}
	if c.Own() && c.User != s.User {
		return fmt.Errorf("connections: %s is an own connection of user %d, not the host's user %d", c.ID, c.User, s.User)
	}
	if s.Worker != "" && SameWorker(s.Worker, c.Worker) && s.Installation == c.Installation {
		return fmt.Errorf("connections: installation %d of %s is the host's default connection", c.Installation, c.Worker)
	}
	for _, x := range have {
		if strings.EqualFold(x.ID, c.ID) || SameWorker(x.Worker, c.Worker) && x.Installation == c.Installation {
			return fmt.Errorf("connections: %s already has the id %s", x.Worker, x.ID)
		}
	}
	e, err := json.Marshal(c)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(append(entries, e))
	if err != nil {
		return err
	}
	s.Set(connectionsField, raw)
	return nil
}

// RemoveConnection removes the entries with the id and leaves every other one
// as it is.
func (s *HostSettings) RemoveConnection(id string) error {
	entries, have, err := s.connectionEntries()
	if err != nil {
		return err
	}
	var kept []json.RawMessage
	for i, c := range have {
		if c.ID != id {
			kept = append(kept, entries[i])
		}
	}
	if len(kept) == 0 {
		delete(s.extra, connectionsField)
		return nil
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	s.Set(connectionsField, raw)
	return nil
}

// Connected reports whether the host has a connection nibfin-host can serve:
// the default one or a named one. Without one nibfin-host does not start.
func (s *HostSettings) Connected() bool {
	if s.Worker != "" {
		return true
	}
	c, err := s.Connections()
	return err != nil || len(c) > 0
}

// QuadletSpec is what the quadlet unit of one instance names.
type QuadletSpec struct {
	User   int64
	Image  string
	Dir    string
	Socket string
	// NoBoot leaves the unit out of the boot targets, for a host without any
	// connection.
	NoBoot bool
}

// unitSafe are the paths and references a unit file line can hold as they
// are.
var unitSafe = regexp.MustCompile(`^[A-Za-z0-9/._@:+-]+$`)

// Quadlet is the nibfin-host quadlet unit (see nibfin-core
// src/host/README.md): the user's Podman socket and NIBFIN_HOST_DIR mounted
// at the same paths, started at boot by the user manager's default.target.
// It sets no pull policy, so the digest image is pulled at boot when it is
// missing, and no Restart=, so nothing retries on a timer.
// It allows 5 minutes to start, as the first start of a new image under
// keep-id remaps its layers and can pass systemd's default of 90 s.
func Quadlet(q QuadletSpec) (string, error) {
	for _, v := range []string{q.Image, q.Dir, q.Socket} {
		if !unitSafe.MatchString(v) || strings.Contains(v, "%") {
			return "", fmt.Errorf("%q has characters a unit file cannot hold", v)
		}
	}
	name := HostName(q.User)
	install := "\n[Install]\nWantedBy=default.target\n"
	if q.NoBoot {
		install = ""
	}
	return "[Unit]\n" +
		"Description=Nibfin station for GitHub user " + HostKey(q.User) + "\n" +
		"After=podman.socket\n" +
		"Requires=podman.socket\n\n" +
		"[Container]\n" +
		"ContainerName=" + name + "\n" +
		"Image=" + q.Image + "\n" +
		"Exec=nibfin host run\n" +
		"UserNS=keep-id:uid=1000,gid=1000\n" +
		"SecurityLabelDisable=true\n" +
		"Volume=" + q.Dir + ":" + q.Dir + "\n" +
		"Volume=" + q.Socket + ":/run/podman/podman.sock\n" +
		"Environment=NIBFIN_HOST_DIR=" + q.Dir + "\n" +
		"Environment=CONTAINER_HOST=unix:///run/podman/podman.sock\n\n" +
		"[Service]\n" +
		"TimeoutStartSec=300\n" +
		install, nil
}

// HostStatus is nibfin-host's status.json as nibfin host status prints it
// (nibfin-core src/host/README.md). Every documented field but each job's
// log path is decoded.
type HostStatus struct {
	// Name is the host name the Worker knows this host by; User the GitHub
	// user id it runs for.
	Name   string `json:"name"`
	User   int64  `json:"user"`
	Worker struct {
		// State is connecting, connected or key-refused; Since is when it
		// became so.
		State string `json:"state"`
		Since string `json:"since"`
	} `json:"worker"`
	Slots map[string]SlotCount `json:"slots"`
	// Shared is the station's count of concurrent jobs and how many are
	// busy, and Providers each provider's busy count; both are nil from an
	// image that does not report them.
	Shared    *SlotCount              `json:"shared"`
	Providers map[string]ProviderBusy `json:"providers"`
	// Verification are the verification slots, apart from the providers';
	// nil from an image that does not report them.
	Verification *SlotCount `json:"verification"`
	Jobs         []HostJob  `json:"jobs"`
	UpdatedAt    string     `json:"updatedAt"`
	// Connections are the links to the named connections' Workers; nil
	// without any, or from an image that does not serve them.
	Connections []ConnectionStatus `json:"connections"`
}

// ConnectionStatus is the link of one named connection.
type ConnectionStatus struct {
	ID     string `json:"id"`
	Worker struct {
		State string `json:"state"`
	} `json:"worker"`
}

// Connection is the link of the connection id; ok is false when the status
// does not list it.
func (s HostStatus) Connection(id string) (ConnectionStatus, bool) {
	for _, c := range s.Connections {
		if c.ID == id {
			return c, true
		}
	}
	return ConnectionStatus{}, false
}

// ProviderBusy is how many of the station's concurrent jobs run for one
// provider.
type ProviderBusy struct {
	Busy int `json:"busy"`
}

// SlotCount is a number of slots, one provider's or the verification ones,
// and how many of them run a job.
type SlotCount struct {
	Total int `json:"total"`
	Busy  int `json:"busy"`
}

// HostJob is one running or held job of status.json. A field whose JSON
// type is not the documented one is left empty and the job is marked
// Malformed, so one bad job never hides the rest of the status.
type HostJob struct {
	ID        string
	Repo      string
	Issue     int
	SHA       string
	Stage     string
	Provider  string
	State     string
	Code      string
	StartedAt string
	// Reason is why nibfin-host holds the job: the cause and the next step,
	// as it wrote them. It is text from outside, so it is cleaned before it
	// is shown.
	Reason    string
	Malformed bool
}

// UnmarshalJSON reads a job field by field.
func (j *HostJob) UnmarshalJSON(raw []byte) error {
	*j = HostJob{}
	var f map[string]json.RawMessage
	if err := json.Unmarshal(raw, &f); err != nil {
		j.Malformed = true
		return nil
	}
	for k, dst := range map[string]any{
		"id": &j.ID, "repo": &j.Repo, "issue": &j.Issue, "sha": &j.SHA, "stage": &j.Stage,
		"provider": &j.Provider, "state": &j.State, "code": &j.Code, "startedAt": &j.StartedAt,
	} {
		v, ok := f[k]
		if !ok || string(v) == "null" {
			continue
		}
		if json.Unmarshal(v, dst) != nil {
			j.Malformed = true
		}
	}
	// The reason only explains a job, so one that is not a text is left out
	// and never makes the job malformed.
	if v, ok := f["reason"]; ok && json.Unmarshal(v, &j.Reason) != nil {
		j.Reason = ""
	}
	return nil
}

// Running counts the running jobs, of provider only when it is not "".
func (s HostStatus) Running(provider string) int {
	n := 0
	for _, j := range s.Jobs {
		if j.State == "running" && (provider == "" || j.Provider == provider) {
			n++
		}
	}
	return n
}

// BusyOf is provider's busy count.
func (s HostStatus) BusyOf(provider string) int {
	if p, ok := s.Providers[provider]; ok {
		return p.Busy
	}
	return s.Slots[provider].Busy
}

// TotalsMatch reports whether the count nibfin-host runs with is the
// settings'. An earlier status has no shared count: its first provider then
// has the whole count.
func (s HostStatus) TotalsMatch(set *HostSettings) bool {
	n := set.Count()
	if s.Shared != nil {
		return s.Shared.Total == n
	}
	if n == 0 {
		for _, v := range s.Slots {
			if v.Total != 0 {
				return false
			}
		}
		return true
	}
	names := set.ProviderNames()
	return len(names) > 0 && s.Slots[names[0]].Total == n
}

// DecodeStatus reads one status document.
func DecodeStatus(raw []byte) (HostStatus, error) {
	var s HostStatus
	if err := json.Unmarshal(raw, &s); err != nil {
		return HostStatus{}, fmt.Errorf("unreadable nibfin-host status: %v", err)
	}
	return s, nil
}

// WatchStatus reads the status documents of nibfin host status --follow
// from r, one after the other however they are framed, and returns once
// done accepts one. It ends with r: io.EOF when the feed ended first.
func WatchStatus(r io.Reader, done func(HostStatus) bool) error {
	dec := json.NewDecoder(r)
	for {
		var s HostStatus
		if err := dec.Decode(&s); err != nil {
			if errors.Is(err, io.EOF) {
				return io.EOF
			}
			return fmt.Errorf("unreadable nibfin-host status: %v", err)
		}
		if done(s) {
			return nil
		}
	}
}
