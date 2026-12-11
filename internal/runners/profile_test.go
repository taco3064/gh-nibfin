package runners

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/profile"
)

// A test profile has its own nibfin-host of the same user beside the one
// without a profile.

func TestProfileInstanceNames(t *testing.T) {
	inv := &HostInventory{Dir: "/d", RuntimeDir: "/r"}
	for _, tc := range []struct{ profile, key, label string }{
		{"", "42", "io.github.taco3064.nibfin.user=42"},
		{"e2e", "42-e2e", "io.github.taco3064.nibfin.instance=42.e2e"},
	} {
		t.Setenv(profile.Env, tc.profile)
		if HostKey(42) != tc.key || HostName(42) != "nibfin-host-"+tc.key || HostService(42) != "nibfin-host-"+tc.key+".service" ||
			inv.HostDir(42) != "/d/"+tc.key || JobLabel(42) != tc.label {
			t.Errorf("%q: %s %s %s", tc.profile, HostName(42), inv.HostDir(42), JobLabel(42))
		}
		u, err := Quadlet(QuadletSpec{User: 42, Image: "img", Dir: inv.HostDir(42), Socket: inv.SocketPath()})
		if err != nil || !strings.Contains(u, "ContainerName=nibfin-host-"+tc.key+"\n") || !strings.Contains(u, "NIBFIN_HOST_DIR=/d/"+tc.key+"\n") {
			t.Errorf("%q unit: %v\n%s", tc.profile, err, u)
		}
	}
}

func TestParseHostsOfBothSets(t *testing.T) {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	line := func(name, settings string) string {
		return "host " + name + " b64:" + b(settings) + " 1 - active \n"
	}
	out := "dirs " + b("/d") + " " + b("/q") + " " + b("/r") + " 1 active\n" +
		line("42-qa", `{"providers":{"claude":{"slots":0}}}`) +
		line("42-e2e", `{"providers":{"claude":{"slots":2}}}`) +
		line("7", `{}`) +
		line("42", `{"providers":{"claude":{"slots":1}}}`) +
		// Directories that are no instance's never fail the read.
		line("42-E2E", `{bad`) + line("42-toolongname", `{}`) + line("42-a-b", `{}`) + line("0-e2e", `{}`) + line("x-e2e", `{}`) + line("42-", `{}`)
	inv, err := ParseHosts(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range inv.Hosts {
		got = append(got, strconv.FormatInt(h.User, 10)+":"+h.Profile)
	}
	if strings.Join(got, " ") != "7: 42: 42:e2e 42:qa" {
		t.Errorf("instances %q", got)
	}
	for p, slots := range map[string]int{"": 1, "e2e": 2, "qa": 0} {
		t.Setenv(profile.Env, p)
		h, ok := inv.Find(42)
		if !ok || h.Profile != p || h.Settings.Count() != slots || h.NeedsAutostart() != (slots > 0) {
			t.Errorf("%q: %+v %v", p, h, ok)
		}
	}
	t.Setenv(profile.Env, "other")
	if h, ok := inv.Find(42); ok {
		t.Errorf("another profile found %+v", h)
	}
	if !(HostInstance{HasUnit: true}).NeedsAutostart() || (HostInstance{}).NeedsAutostart() {
		t.Error("autostart need of a bare instance")
	}
}

func TestSelectInstance(t *testing.T) {
	parse := func(raw string) *HostSettings {
		s, err := ParseSettings([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	instance := func(s *HostSettings) string {
		var m map[string]any
		if err := json.Unmarshal(s.Encode(), &m); err != nil {
			t.Fatal(err)
		}
		v, ok := m["instance"].(string)
		if !ok {
			return "-"
		}
		return v
	}
	for _, tc := range []struct {
		profile, raw, want string
		selected           bool
	}{
		{"", `{}`, "-", true},
		{"", `{"instance":"kept"}`, "kept", true},
		{"e2e", `{}`, "e2e", false},
		{"e2e", `{"instance":"qa"}`, "e2e", false},
		{"e2e", `{"instance":"e2e"}`, "e2e", true},
		{"e2e", `{"instance":1}`, "e2e", false},
	} {
		t.Setenv(profile.Env, tc.profile)
		cur := parse(tc.raw)
		before := string(cur.Encode())
		if cur.InstanceSelected() != tc.selected {
			t.Errorf("%q %s: selected %v", tc.profile, tc.raw, !tc.selected)
		}
		next := cur.Clone()
		next.SelectInstance()
		if got := instance(next); got != tc.want || !next.InstanceSelected() {
			t.Errorf("%q %s: instance %s", tc.profile, tc.raw, got)
		}
		if string(cur.Encode()) != before {
			t.Errorf("%q %s: the copy changed its source", tc.profile, tc.raw)
		}
	}
}
