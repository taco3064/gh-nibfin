package initrepo

import (
	"context"
	"reflect"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// TestInitReportsItsItems checks that the items init reports while it plans
// are its plan's items, with the same values and in plan order.
func TestInitReportsItsItems(t *testing.T) {
	notAdmin := newFake("app")
	notAdmin.admin = false
	for name, f := range map[string]*fakeGitHub{"no old files": newFake("app"), "old files": withOldWorkflows(), "not admin": notAdmin} {
		t.Run(name, func(t *testing.T) {
			stubWorker(t, f)
			var checks []string
			var checked []op.Step
			ctx := op.WithPlanProgress(context.Background(), func(e op.PlanEvent) {
				if e.Kind == op.PlanChecking {
					checks = append(checks, e.Check)
				} else {
					checked = append(checked, e.Steps...)
				}
			})
			p, err := New(Params{Repo: "github.com/o/app"}).Plan(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(checked, p.Steps) {
				t.Errorf("checked items differ from the plan:\nchecked %+v\nplan    %+v", checked, p.Steps)
			}
			if len(checks) == 0 || checks[0] != "repository github.com/o/app" {
				t.Errorf("checks %q", checks)
			}
		})
	}
}
