package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// planOp is an operation with a fixed plan that records whether it applied.
type planOp struct {
	plan    op.Plan
	planErr error
	apply   error
	applied *bool
}

func (o planOp) Plan(context.Context) (op.Plan, error) { return o.plan, o.planErr }
func (o planOp) Apply(context.Context, op.Plan) error {
	if o.applied != nil {
		*o.applied = true
	}
	return o.apply
}
func (o planOp) ReadBack(context.Context, op.Plan) (op.Result, error) {
	return op.Result{op.ResultNotes: []string{"done"}}, nil
}

var samplePlan = op.Plan{Operation: "station add", Confirm: true, Steps: []op.Step{
	{ID: "linger", Action: "enable linger", Target: "host", Current: "disabled", Next: "enabled"},
	{ID: "socket", Action: "enable socket", Target: "host", NoChange: true, Current: "active", Next: "active"},
}}

func TestConfirmerShowsThePlanWithoutATerminal(t *testing.T) {
	var errOut bytes.Buffer
	ok, err := confirmer{stdin: strings.NewReader(""), stderr: &errOut}.Confirm(samplePlan)
	if ok || op.Code(err) != op.CodeConfirmationRequired {
		t.Fatalf("Confirm = %v, %v", ok, err)
	}
	if !strings.HasPrefix(errOut.String(), "station add will:\n") || !strings.Contains(errOut.String(), "enable linger") {
		t.Errorf("stderr = %q", errOut.String())
	}
	if p := op.PlanOf(err); p == nil || len(p.Steps) != 2 {
		t.Errorf("error plan = %+v", p)
	}
	errOut.Reset()
	if ok, err := (confirmer{yes: true, stderr: &errOut}).Confirm(samplePlan); !ok || err != nil || errOut.Len() != 0 {
		t.Errorf("--yes: %v, %v, %q", ok, err, errOut.String())
	}
}

func fakeOps(t *testing.T, o op.Operation) {
	t.Helper()
	old := ops
	t.Cleanup(func() { ops = old })
	ops.StationAdd = func(op.StationAddParams) op.Operation { return o }
	ops.StationRemove = func(op.StationRemoveParams) op.Operation { return o }
}

func TestJSONOfTheThreeCommands(t *testing.T) {
	fakeRepo(t)
	applied := false
	fakeOps(t, planOp{plan: samplePlan, applied: &applied})
	for _, args := range [][]string{{"station", "add", "claude"}, {"station", "remove", "claude"}} {
		code, stdout, _ := execute(t, append(args, "--yes", "--json")...)
		var got struct {
			Plan   op.Plan
			Result map[string]any
		}
		if code != 0 || json.Unmarshal([]byte(stdout), &got) != nil || len(got.Plan.Steps) != 2 || got.Plan.Steps[0].Next != "enabled" || !got.Plan.Steps[1].NoChange || got.Result["notes"] == nil {
			t.Errorf("%v: %d %s", args, code, stdout)
		}
		if dec := json.NewDecoder(strings.NewReader(stdout)); dec.Decode(&got) != nil || dec.More() {
			t.Errorf("%v: stdout is not one object: %s", args, stdout)
		}
	}
	if !applied {
		t.Error("nothing applied")
	}

	// Text mode prints the read-back, not JSON.
	code, stdout, _ := execute(t, "station", "add", "claude", "--yes")
	if code != 0 || strings.HasPrefix(stdout, "{") {
		t.Errorf("text: %d %q", code, stdout)
	}
}

func TestJSONFailureCarriesThePlan(t *testing.T) {
	fakeRepo(t)
	fakeOps(t, planOp{plan: samplePlan, apply: op.ErrorWithCommand(op.CodeStationInstallFailed, "sudo loginctl enable-linger $USER", "no; enable it with: sudo loginctl enable-linger $USER")})
	code, stdout, stderr := execute(t, "station", "add", "claude", "--yes", "--json")
	var got map[string]any
	if code != 1 || json.Unmarshal([]byte(stdout), &got) != nil {
		t.Fatalf("%d %q", code, stdout)
	}
	if got["code"] != op.CodeStationInstallFailed || got["command"] != "sudo loginctl enable-linger $USER" || got["plan"] == nil || !strings.HasPrefix(stderr, "station_install_failed: no; enable it with: sudo") {
		t.Errorf("object %v, stderr %q", got, stderr)
	}

	// Without a terminal and without --yes: the plan on stderr and in the object.
	applied := false
	fakeOps(t, planOp{plan: samplePlan, applied: &applied})
	code, stdout, stderr = execute(t, "station", "remove", "claude", "--json")
	got = nil
	if code != 1 || json.Unmarshal([]byte(stdout), &got) != nil || got["code"] != op.CodeConfirmationRequired || got["plan"] == nil || applied {
		t.Errorf("%d %q applied=%v", code, stdout, applied)
	}
	if !strings.Contains(stderr, "station add will:") || !strings.Contains(stderr, "confirmation_required:") {
		t.Errorf("stderr %q", stderr)
	}

	// A plan that failed has none.
	fakeOps(t, planOp{planErr: op.Errorf(op.CodeNoStations, "none")})
	_, stdout, _ = execute(t, "station", "remove", "claude", "--json")
	got = nil
	if json.Unmarshal([]byte(stdout), &got) != nil || got["code"] != op.CodeNoStations {
		t.Errorf("%q", stdout)
	}
	if _, ok := got["plan"]; ok {
		t.Errorf("plan without a plan: %q", stdout)
	}
}

func TestNoPromptFlagReachesTheOperation(t *testing.T) {
	fakeRepo(t)
	old := ops
	t.Cleanup(func() { ops = old })
	var got op.StationAddParams
	ops.StationAdd = func(p op.StationAddParams) op.Operation { got = p; return recordingOp{} }
	execute(t, "station", "add", "claude", "--no-prompt")
	if !got.NoPrompt || got.Terminal != nil || got.Interact != nil {
		t.Errorf("with --no-prompt: %+v", got)
	}
	execute(t, "station", "add", "claude")
	if got.NoPrompt || got.Interact == nil {
		t.Errorf("without --no-prompt: %+v", got)
	}
}
