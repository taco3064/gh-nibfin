package op

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStepBlockedJSON(t *testing.T) {
	b, _ := json.Marshal(Step{ID: "a"})
	if strings.Contains(string(b), "blocked") {
		t.Errorf("unblocked step carries blocked: %s", b)
	}
	b, _ = json.Marshal(Step{ID: "a", Blocked: &Blocked{Code: "c", Next: "n"}})
	if !strings.Contains(string(b), `"blocked":{"code":"c","next":"n"}`) {
		t.Errorf("blocked step: %s", b)
	}
	steps := []Step{{ID: "a", Blocked: &Blocked{}}, {ID: "b"}, {ID: "c", NoChange: true}}
	if got := Appliable(steps); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("Appliable %+v", got)
	}
}
