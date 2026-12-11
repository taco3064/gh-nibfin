package runners

import (
	"strings"
	"testing"
)

func relaySpec() RelaySpec {
	return RelaySpec{User: 42, Binary: "/home/u/.local/share/nibfin/relay/gh-nibfin-42", GH: "/usr/bin/gh",
		Commands: "/home/u/.local/share/nibfin/host/42/commands",
		Env:      []RelayEnv{{"PATH", "/usr/local/bin:/usr/bin"}, {"NIBFIN_PROFILE", "stg"}}}
}

func TestRelayUnits(t *testing.T) {
	path, service, err := RelayUnits(relaySpec())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PathChanged=/home/u/.local/share/nibfin/host/42/commands\n", "MakeDirectory=yes\n", "DirectoryMode=0700\n", "WantedBy=default.target\n", "Description=Nibfin MCP command relay of station 42\n"} {
		if !strings.Contains(path, want) {
			t.Errorf("path unit lacks %q:\n%s", want, path)
		}
	}
	for _, want := range []string{"StartLimitIntervalSec=0\n", "Type=exec\n", "ExecStart=/home/u/.local/share/nibfin/relay/gh-nibfin-42 relay --user 42\n",
		"Environment=GH_PATH=/usr/bin/gh\n", "Environment=PATH=/usr/local/bin:/usr/bin\n", "Environment=NIBFIN_PROFILE=stg\n", "WantedBy=default.target\n"} {
		if !strings.Contains(service, want) {
			t.Errorf("service lacks %q:\n%s", want, service)
		}
	}
	if strings.Contains(service, "Restart=") || strings.Contains(service, "TOKEN") {
		t.Errorf("service:\n%s", service)
	}
}

func TestRelayUnitsRefuseUnsafeValues(t *testing.T) {
	for name, edit := range map[string]func(*RelaySpec){
		"binary with a space": func(s *RelaySpec) { s.Binary = "/home/a b/gh-nibfin" },
		"gh with a percent":   func(s *RelaySpec) { s.GH = "/usr/%h/gh" },
		"commands with $":     func(s *RelaySpec) { s.Commands = "/home/$USER/commands" },
		"an env value":        func(s *RelaySpec) { s.Env = []RelayEnv{{"PATH", "/a b"}} },
		"an env name":         func(s *RelaySpec) { s.Env = []RelayEnv{{"A=B", "x"}} },
	} {
		s := relaySpec()
		edit(&s)
		if _, _, err := RelayUnits(s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRelayNamesAndVersion(t *testing.T) {
	if RelayName(42) != "nibfin-relay-42" || RelayPathUnit(42) != "nibfin-relay-42.path" || RelayServiceUnit(42) != "nibfin-relay-42.service" {
		t.Error("names")
	}
	for v, ok := range map[string]bool{"v1.2.3": true, "development": true, "": false, "a b": false, ".x": false, strings.Repeat("a", 65): false} {
		if RelayVersionPattern.MatchString(v) != ok {
			t.Errorf("version %q", v)
		}
	}
}
