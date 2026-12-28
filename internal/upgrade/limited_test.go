package upgrade

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// upgrade of a station limited to named repositories reads no gh user and no
// installation, with or without a gh sign-in.
func TestUpgradeALimitedStation(t *testing.T) {
	h := &fakeNibfinHost{image: "old"}
	useSide(t, &fakeSide{})
	newSide = func() (side, error) {
		t.Error("read with a gh account")
		return nil, errors.New("no gh sign-in")
	}
	findLimited = func(context.Context) op.LimitedStation { return op.LimitedStation{Found: true, User: 7} }
	old := findHost
	t.Cleanup(func() { findHost = old })
	findHost = func(_ context.Context, user int64) (nibfinHost, error) {
		if user != 7 {
			t.Errorf("host of user %d", user)
		}
		return h, nil
	}
	c, p, r, err := runHosted(t, Params{})
	if err != nil || !c.asked || h.pulls != 1 || len(h.applied) != 1 {
		t.Fatalf("%v %v %+v", err, r, h)
	}
	if len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "not checked here") {
		t.Errorf("notes %v", p.Notes)
	}
}
