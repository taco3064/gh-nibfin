package dashboard

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

// The registration code form has no count of its own; the host routes reach
// their entries with the decoded params, and a read-only plan is read back at
// once.
func TestHostRoutes(t *testing.T) {
	var got []any
	list := &fakeOp{plan: op.Plan{Operation: "station list", ReadOnly: true}}
	s := &server{o: Options{Ops: Ops{
		StationAdd: func(p op.StationAddParams) op.Operation { got = append(got, p.Code, p.Jobs); return list },
		HostCode:   func(p setup.HostCodeParams) op.Operation { got = append(got, p); return list },
		HostList:   func(p setup.HostListParams) op.Operation { got = append(got, p); return list },
		HostRevoke: func(p setup.HostRevokeParams) op.Operation { got = append(got, p); return list },
	}}}
	for _, c := range []struct{ command, body string }{
		{"station-add", `{"code":"c"}`},
		{"station-add", `{"code":"c","jobs":2}`},
		{"station-add", `{"provider":"claude"}`},
		{"station-code", `{"org":"acme"}`},
		{"station-list", ``},
		{"station-revoke", `{"station":"42:box"}`},
	} {
		if _, _, err := s.build(c.command, httptest.NewRequest("POST", "/", strings.NewReader(c.body)), newInteractor()); err != nil {
			t.Errorf("%s %s: %v", c.command, c.body, err)
		}
	}
	want := []any{"c", 2, "c", 2, "", op.DefaultRunnerAddCount, setup.HostCodeParams{Org: "acme"}, setup.HostListParams{}, setup.HostRevokeParams{Host: "42:box"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries got %v, want %v", got, want)
	}
	body, err := s.planned(context.Background(), "station-list", list, newInteractor())
	if err != nil || body["id"] != nil || body["result"] == nil {
		t.Errorf("read-only plan: %v %v", body, err)
	}
}
