package cmd

import (
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

func TestHostListText(t *testing.T) {
	old := ops
	t.Cleanup(func() { ops = old })
	var got []setup.HostListParams
	r := op.Result{
		"worker": "https://nibfin-42.octo.workers.dev",
		"hosts": []setup.RegisteredHost{
			{UserID: 42, Name: "box", Login: "Octo", Online: true, CreatedAt: "2026-12-08T10:00:00.000Z"},
			{UserID: 42, Name: "rented", Login: "Octo", Code: true, CreatedAt: "2026-12-08T11:00:00.000Z"},
		},
		op.ResultNotes: []string{},
	}
	ops.HostList = func(p setup.HostListParams) op.Operation {
		got = append(got, p)
		return statusOp{r}
	}
	code, stdout, stderr := execute(t, "station", "list", "--org", "acme")
	want := "42:box  Octo, gh, online, created 2026-12-08T10:00:00.000Z\n42:rented  Octo, code, offline, created 2026-12-08T11:00:00.000Z\n"
	if code != 0 || stdout != want || stderr != "" || len(got) != 1 || got[0].Org != "acme" {
		t.Errorf("host list: %d %q %q %+v", code, stdout, stderr, got)
	}
	code, stdout, _ = execute(t, "station", "list", "--json")
	if code != 0 || !strings.Contains(stdout, `"userId": 42`) {
		t.Errorf("--json: %d %s", code, stdout)
	}
}

func TestHostCommandInputs(t *testing.T) {
	old := ops
	t.Cleanup(func() { ops = old })
	var revoked setup.HostRevokeParams
	ops.HostRevoke = func(p setup.HostRevokeParams) op.Operation { revoked = p; return recordingOp{} }
	var added op.StationAddParams
	ops.StationAdd = func(p op.StationAddParams) op.Operation { added = p; return recordingOp{} }

	execute(t, "station", "revoke", "42:box", "--org", "acme", "--yes")
	if revoked.Host != "42:box" || revoked.Org != "acme" {
		t.Errorf("revoke %+v", revoked)
	}
	execute(t, "station", "add", "claude", "--code", "77.c0de", "--yes")
	if added.Code != "77.c0de" || added.Provider != "claude" || added.Jobs != op.DefaultRunnerAddCount || added.VerificationJobs != nil {
		t.Errorf("station add %+v", added)
	}
	for _, args := range [][]string{{"runner"}, {"host"}, {"station"}, {"station", "nope"}, {"station", "revoke"}, {"station", "add", "claude", "--code", ""}, {"station", "add", "--code", "77.c0de"}, {"station", "add", "claude", "--org", "acme"}, {"station", "add", "claude", "--worker", "https://nibfin-77.acme.workers.dev"}, {"runner", "add", "claude"}, {"host", "list"}} {
		code, _, stderr := execute(t, args...)
		if code == 0 || !strings.HasPrefix(stderr, op.CodeInvalidArgument+":") {
			t.Errorf("%v: %d %q", args, code, stderr)
		}
	}
}
