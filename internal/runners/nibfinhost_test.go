package runners

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const sampleSettings = `{"worker":"https://nibfin-7.octo.workers.dev","user":7,"name":"box-1a2b3c4d","image":"img@sha256:1",
"providers":{"scripted":{"slots":1},"claude":{"slots":2,"model":"opus"}},"limits":{"enabled":false},"future":[1, 2]}`

func TestSettingsKeepWhatGhDoesNotOwn(t *testing.T) {
	s, err := ParseSettings([]byte(sampleSettings))
	if err != nil {
		t.Fatal(err)
	}
	if s.Slots("claude") != 2 || s.Slots("scripted") != 1 || s.Slots("codex") != 0 || s.Count() != 3 || !s.Has("limits") || s.Has("nope") {
		t.Fatalf("parsed %+v", s)
	}
	if s.Providers[1].Model() != "opus" || s.Providers[0].Model() != "" {
		t.Errorf("models %+v", s.Providers)
	}
	c := s.Clone()
	c.Providers[1].Slots = 4
	c.AddProvider("codex")
	if s.Slots("claude") != 2 || len(s.Providers) != 2 {
		t.Error("Clone shares the providers")
	}
	again, err := ParseSettings(c.Encode())
	if err != nil {
		t.Fatalf("%v\n%s", err, c.Encode())
	}
	var names []string
	for _, p := range again.Providers {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "scripted,claude,codex" || again.Slots("claude") != 4 || again.Providers[1].Model() != "opus" {
		t.Errorf("round trip %s", c.Encode())
	}
	if again.Worker != s.Worker || again.User != 7 || again.Name != s.Name || again.Image != s.Image || !again.Has("future") || !again.Has("limits") {
		t.Errorf("round trip %+v", again)
	}
	if !again.Equal(c) || again.Equal(s) || (*HostSettings)(nil).Equal(s) {
		t.Error("Equal")
	}
	empty := &HostSettings{}
	empty.Set("limits", json.RawMessage(`{"enabled": false}`))
	if !strings.Contains(string(empty.Encode()), `"providers": {}`) || !strings.Contains(string(empty.Encode()), `"limits": {"enabled":false}`) {
		t.Errorf("empty %s", empty.Encode())
	}
	for _, bad := range []string{`[]`, `{"user":"x"}`, `{"providers":[]}`, `{"providers":{"claude":{"slots":"x"}}}`, `{"providers":{"claude":1}}`} {
		if _, err := ParseSettings([]byte(bad)); err == nil {
			t.Errorf("ParseSettings(%s) accepted", bad)
		}
	}
}

func TestQuadlet(t *testing.T) {
	u, err := Quadlet(QuadletSpec{User: 7, Image: "ghcr.io/taco3064/nibfin@sha256:ab", Dir: "/home/u/.local/share/nibfin/host/7", Socket: "/run/user/1000/podman/podman.sock"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ContainerName=nibfin-host-7\n", "Image=ghcr.io/taco3064/nibfin@sha256:ab\n", "Exec=nibfin host run\n", "UserNS=keep-id:uid=1000,gid=1000\n", "SecurityLabelDisable=true\n",
		"Volume=/home/u/.local/share/nibfin/host/7:/home/u/.local/share/nibfin/host/7\n", "Volume=/run/user/1000/podman/podman.sock:/run/podman/podman.sock\n",
		"Environment=NIBFIN_HOST_DIR=/home/u/.local/share/nibfin/host/7\n", "Environment=CONTAINER_HOST=unix:///run/podman/podman.sock\n", "[Service]\nTimeoutStartSec=300\n", "WantedBy=default.target\n"} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
	if strings.Contains(u, "Restart=") || strings.Contains(u, "Pull=") {
		t.Errorf("unit retries or sets a pull policy:\n%s", u)
	}
	if _, err := Quadlet(QuadletSpec{User: 7, Image: "x", Dir: "/home/a b", Socket: "/s"}); err == nil {
		t.Error("a path with a space was accepted")
	}
	if HostService(7) != "nibfin-host-7.service" {
		t.Error(HostService(7))
	}
}

func TestParseHosts(t *testing.T) {
	out := "dirs " + b64("/d") + " " + b64("/q") + " " + b64("/run/user/1") + " 1 active\n" +
		"host 9 - 0 - inactive " + b64("") + "\n" +
		"host 7 b64:" + b64(sampleSettings) + " 1 b64:" + b64("[Unit]\n") + " active " + b64("img@sha256:1\n") + "\n" +
		"host 8 b64:" + b64("{bad") + " 0 - failed " + b64("") + "\n"
	inv, err := ParseHosts(out)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Dir != "/d" || inv.QuadletDir != "/q" || !inv.Quadlet || inv.Socket != "active" || inv.SocketPath() != "/run/user/1/podman/podman.sock" || inv.HostDir(7) != "/d/7" {
		t.Errorf("inventory %+v", inv)
	}
	h, ok := inv.Find(7)
	if !ok || h.Settings == nil || !h.Key || !h.HasUnit || h.Unit != "[Unit]\n" || !h.Running() || h.Image != "img@sha256:1" || inv.Hosts[0].User != 7 {
		t.Errorf("host 7 %+v", h)
	}
	if h, _ := inv.Find(8); h.Settings != nil || h.SettingsErr == "" || h.Running() {
		t.Errorf("host 8 %+v", h)
	}
	if _, ok := inv.Find(1); ok {
		t.Error("found 1")
	}
	for _, bad := range []string{
		"", "host 7 - 0 - x " + b64(""),
		"dirs " + b64("rel") + " " + b64("/q") + " " + b64("/r") + " 1 active",
		"dirs " + b64("/d") + " " + b64("/q") + " " + b64("/r") + " 1 active\nhost x - 0 - x " + b64(""),
		"dirs " + b64("/d") + " " + b64("/q") + " " + b64("/r") + " 1 active\nhost 7 zz 0 - x " + b64(""),
		"dirs " + b64("/d") + " " + b64("/q") + " " + b64("/r") + " 1 active\nhost 7 - 0 b64:!! x " + b64(""),
		"dirs " + b64("/d") + " " + b64("/q") + " " + b64("/r") + " 1 active\nhost 7 - 0 - x !!",
	} {
		if _, err := ParseHosts(bad); err == nil {
			t.Errorf("ParseHosts(%q) accepted", bad)
		}
	}
}

type shHost struct{ env []string }

func (s shHost) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "sh", append([]string{"-c", script, "nibfin"}, args...)...)
	c.Env = append(os.Environ(), s.env...)
	return c
}

func TestReadHostsUnderSh(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the script runs on the Linux host")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\necho active\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "podman"), []byte("#!/bin/sh\necho img@sha256:1\n"), 0o755)
	gen := filepath.Join(root, "quadlet")
	os.WriteFile(gen, []byte("#!/bin/sh\n"), 0o755)
	data, conf := filepath.Join(root, "data"), filepath.Join(root, "conf")
	os.MkdirAll(filepath.Join(data, "nibfin", "host", "7"), 0o755)
	os.MkdirAll(filepath.Join(data, "nibfin", "host", "notauser"), 0o755)
	os.WriteFile(filepath.Join(data, "nibfin", "host", "7", "settings.json"), []byte(sampleSettings), 0o600)
	os.WriteFile(filepath.Join(data, "nibfin", "host", "7", "host-key"), []byte("secret"), 0o600)
	os.MkdirAll(filepath.Join(conf, "containers", "systemd"), 0o755)
	os.WriteFile(filepath.Join(conf, "containers", "systemd", "nibfin-host-7.container"), []byte("[Unit]\n"), 0o644)
	old := QuadletGenerators
	QuadletGenerators = []string{filepath.Join(root, "missing"), gen}
	defer func() { QuadletGenerators = old }()
	sh := shHost{env: []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "XDG_DATA_HOME=" + data, "XDG_CONFIG_HOME=" + conf, "XDG_RUNTIME_DIR=/run/user/1"}}
	inv, err := ReadHosts(context.Background(), sh)
	if err != nil {
		t.Fatal(err)
	}
	h, ok := inv.Find(7)
	if !inv.Quadlet || inv.Socket != "active" || len(inv.Hosts) != 1 || !ok || !h.Key || h.Unit != "[Unit]\n" || h.Image != "img@sha256:1" || h.Settings.Slots("claude") != 2 {
		t.Errorf("inventory %+v %+v", inv, h)
	}
	if _, err := ReadHosts(context.Background(), shHost{env: []string{"PATH=/nonexistent"}}); err == nil {
		t.Error("a failing script read")
	}
}

func TestStatus(t *testing.T) {
	doc := `{"worker":{"state":"connected"},"slots":{"claude":{"total":2,"busy":1},"scripted":{"total":1,"busy":0}},"jobs":[{"provider":"claude","state":"running"},{"state":"held"}]}`
	s, err := DecodeStatus([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	set, _ := ParseSettings([]byte(sampleSettings))
	if s.Worker.State != "connected" || s.Running("") != 1 || s.Running("codex") != 0 || s.BusyOf("claude") != 1 {
		t.Errorf("status %+v", s)
	}
	// An earlier status: the first provider has the whole count.
	set.Convert()
	if s.TotalsMatch(set) {
		t.Error("an earlier status matches another count")
	}
	whole := HostStatus{Slots: map[string]SlotCount{"scripted": {Total: 3}, "claude": {}}}
	if !whole.TotalsMatch(set) {
		t.Error("the first provider's total does not match")
	}
	// The shared count decides when the status has it.
	s, _ = DecodeStatus([]byte(`{"shared":{"total":3,"busy":2},"providers":{"claude":{"busy":2}}}`))
	if !s.TotalsMatch(set) || s.BusyOf("claude") != 2 || s.BusyOf("scripted") != 0 {
		t.Errorf("shared status %+v", s)
	}
	set.Jobs = 4
	if s.TotalsMatch(set) {
		t.Error("totals match after a change")
	}
	none := &HostSettings{}
	if (HostStatus{Slots: map[string]SlotCount{"claude": {Total: 1}}}).TotalsMatch(none) || !(HostStatus{}).TotalsMatch(none) {
		t.Error("totals of a station without providers")
	}
	if _, err := DecodeStatus([]byte("{")); err == nil {
		t.Error("bad status decoded")
	}
	idle := `{"jobs":[]}`
	seen := 0
	err = WatchStatus(strings.NewReader(doc+"\n"+doc+idle), func(s HostStatus) bool { seen++; return s.Running("") == 0 })
	if err != nil || seen != 3 {
		t.Errorf("watch = %v after %d", err, seen)
	}
	if err := WatchStatus(strings.NewReader(doc), func(HostStatus) bool { return false }); err != io.EOF {
		t.Errorf("ended feed = %v", err)
	}
	if err := WatchStatus(strings.NewReader("{x"), func(HostStatus) bool { return false }); err == nil || err == io.EOF {
		t.Errorf("bad feed = %v", err)
	}
}

func TestDecodeStatusJobs(t *testing.T) {
	s, err := DecodeStatus([]byte(`{"name":"box","user":42,"worker":{"state":"connected","since":"t"},
"slots":{"claude":{"total":2,"busy":1}},"updatedAt":"u",
"jobs":[{"id":"a","repo":"o/r","issue":7,"sha":null,"stage":"deliver","provider":"claude","state":"running","code":"C","startedAt":"s","log":"/l"},
{"id":"b","issue":"seven","state":"held"},"not an object"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "box" || s.User != 42 || s.Worker.Since != "t" || s.UpdatedAt != "u" || s.BusyOf("claude") != 1 || s.Running("") != 1 {
		t.Errorf("status = %+v", s)
	}
	want := HostJob{ID: "a", Repo: "o/r", Issue: 7, Stage: "deliver", Provider: "claude", State: "running", Code: "C", StartedAt: "s"}
	if len(s.Jobs) != 3 || s.Jobs[0] != want || !s.Jobs[1].Malformed || s.Jobs[1].ID != "b" || s.Jobs[1].State != "held" || !s.Jobs[2].Malformed {
		t.Errorf("jobs = %+v", s.Jobs)
	}
}

// The reason is read apart from the checked fields: one that is not a text is
// left out and leaves the job usable.
func TestDecodeStatusJobReason(t *testing.T) {
	for doc, want := range map[string]string{
		`{"state":"held","reason":"CODE: cause; do this"}`: "CODE: cause; do this",
		`{"state":"held"}`:                    "",
		`{"state":"held","reason":null}`:      "",
		`{"state":"held","reason":7}`:         "",
		`{"state":"held","reason":{"a":"b"}}`: "",
		`{"state":"held","reason":["x"]}`:     "",
	} {
		s, err := DecodeStatus([]byte(`{"jobs":[` + doc + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		if j := s.Jobs[0]; j.Reason != want || j.Malformed || j.State != "held" {
			t.Errorf("%s: %+v", doc, j)
		}
	}
}

func TestConvertAndEncodeTheSharedCount(t *testing.T) {
	s, err := ParseSettings([]byte(`{"user":7,"providers":{"claude":{"slots":60,"model":"opus"},"codex":{"slots":0},"scripted":{"slots":9}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Count() != MaxSlots || s.HasProvider("codex") || !s.HasProvider("claude") {
		t.Errorf("older form: %d %v", s.Count(), s.ProviderNames())
	}
	s.Convert()
	out := string(s.Encode())
	for _, want := range []string{`"slots": 64,`, `"claude": {"model":"opus"}`, `"scripted": {}`} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "codex") || strings.Contains(out, "jobsAuto") || strings.Count(out, `"slots"`) != 1 {
		t.Errorf("encoded:\n%s", out)
	}
	s.JobsAuto = true
	again, err := ParseSettings(s.Encode())
	if err != nil || again.Jobs != 64 || !again.JobsAuto || !again.Equal(s) {
		t.Errorf("round trip: %v %s", err, s.Encode())
	}
	again.RemoveProvider("claude")
	if again.Count() != 64 || s.Count() != 64 || len(s.Providers) != 2 {
		t.Errorf("after one removal: %s", again.Encode())
	}
	again.RemoveProvider("scripted")
	if again.Count() != 0 || again.JobsAuto || strings.Contains(string(again.Encode()), "slots") {
		t.Errorf("after the last removal: %s", again.Encode())
	}
}

func TestParseHostsSlice(t *testing.T) {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	dirs := "dirs " + b("/h") + " " + b("/q") + " " + b("/r") + " 1 active\n"
	inv, err := ParseHosts(dirs + "slice b64:" + b("[Slice]\n") + " active\n")
	if err != nil || !inv.Slice.Present || inv.Slice.Text != "[Slice]\n" || inv.Slice.Active != "active" {
		t.Errorf("slice: %v %+v", err, inv)
	}
	if _, err := ParseHosts(dirs + "slice x active\n"); err == nil {
		t.Error("a bad slice field")
	}
	if k := (HostInstance{User: 7, Profile: "e2e"}).InstanceKey(); k != "7-e2e" {
		t.Errorf("key %s", k)
	}
}
