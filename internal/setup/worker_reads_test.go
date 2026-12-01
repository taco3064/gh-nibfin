package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// readsWorker serves fixed answers per path and records the credential of
// each request.
func readsWorker(t *testing.T, answers map[string]any) (RecordedWorker, *[]string) {
	t.Helper()
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.URL.Path+" "+r.Header.Get("Authorization"))
		a, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if code, ok := a.(int); ok {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "HOST_KEY_INVALID", "message": "unknown key"})
			return
		}
		_ = json.NewEncoder(w).Encode(a)
	}))
	t.Cleanup(srv.Close)
	return RecordedWorker{w: worker{base: srv.URL, token: "gh-tok"}, o: owner{Login: "Octo", ID: userID, Type: typeUser}}, &auth
}

func TestWorkerHostStatus(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	w, auth := readsWorker(t, map[string]any{"/status": map[string]any{
		"hosts": []any{
			map[string]any{"name": "box", "login": "Octo", "online": true, "slots": map[string]any{"claude": 2, "Bad Name": 1}, "busy": 1},
			map[string]any{"name": "bad host!", "login": "Octo"},
		},
		"slots": map[string]any{"claude": map[string]any{"total": 2, "busy": 1}}, "queued": 3, "running": 1,
		"records": []any{
			map[string]any{"repo": "o/r", "issue": 7, "stage": "shape", "host": "box", "startedAt": 1764583200000, "endedAt": 1764583260000, "result": "done"},
			map[string]any{"repo": "o/r", "sha": sha, "stage": "finish", "host": "box", "startedAt": 1764583200000, "endedAt": 1764583260000, "result": "failed"},
			map[string]any{"repo": "o/r", "issue": 7, "stage": "nap", "host": "box", "startedAt": 1, "endedAt": 2, "result": "done"},
			map[string]any{"repo": "o/r", "issue": 7, "stage": "shape", "host": "box", "startedAt": 0, "endedAt": 2, "result": "done"},
		},
	}})
	st, err := w.HostStatus(context.Background(), "hk-secret")
	if err != nil {
		t.Fatal(err)
	}
	if st.Queued != 3 || st.Running != 1 || st.Invalid != 3 || len(st.Hosts) != 1 || len(st.Records) != 2 {
		t.Fatalf("status = %+v", st)
	}
	if h := st.Hosts[0]; h.Name != "box" || !h.Online || h.Busy != 1 || len(h.Slots) != 1 || h.Slots["claude"] != 2 {
		t.Errorf("host = %+v", h)
	}
	want := JobRecord{Repo: "o/r", Issue: 7, Stage: "shape", Host: "box", StartedAt: "2025-12-01T10:00:00Z", EndedAt: "2025-12-01T10:01:00Z", Result: "done"}
	if st.Records[0] != want || st.Records[1].SHA != sha {
		t.Errorf("records = %+v", st.Records)
	}
	if (*auth)[0] != "/status Bearer hk-secret" {
		t.Errorf("auth = %q", *auth)
	}
	if _, err := w.HostStatus(context.Background(), ""); op.Code(err) != op.CodeWorkerMissing || len(*auth) != 1 {
		t.Errorf("no key: %v %q", err, *auth)
	}
}

func TestWorkerHostStatusRefused(t *testing.T) {
	w, _ := readsWorker(t, map[string]any{"/status": http.StatusUnauthorized})
	_, err := w.HostStatus(context.Background(), "hk-secret")
	if op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "HOST_KEY_INVALID") || strings.Contains(err.Error(), "hk-secret") {
		t.Errorf("err = %v", err)
	}
}

func TestWorkerLiveAndRegistrations(t *testing.T) {
	w, auth := readsWorker(t, map[string]any{
		"/live": map[string]any{"build": "x", "hosts": map[string]any{"online": 1, "total": 2},
			"slots": map[string]any{"claude": map[string]any{"total": 2, "busy": 1}, "NO": map[string]any{"total": 1}}, "queued": 3, "running": -1},
		"/repos": map[string]any{"repos": []any{
			map[string]any{"repo": "o/r", "by": "Octo", "at": 1764583200000},
			map[string]any{"repo": "o/s", "by": "bad login!", "at": "2026-11-30T08:00:00+08:00"},
			map[string]any{"repo": "o/t"},
			map[string]any{"repo": "../x"},
		}},
	})
	l, err := w.Live(context.Background())
	if err != nil || l.HostsOnline != 1 || l.HostsTotal != 2 || l.Queued != 3 || l.Running != 0 || len(l.Slots) != 1 || l.Slots["claude"] != (op.HostSlot{Provider: "claude", Total: 2, Busy: 1}) {
		t.Errorf("live = %+v %v", l, err)
	}
	regs, err := w.Registrations(context.Background())
	want := []Registration{{Repo: "o/r", By: "Octo", At: "2025-12-01T10:00:00Z"}, {Repo: "o/s", At: "2026-11-30T00:00:00Z"}, {Repo: "o/t"}}
	if err != nil || len(regs) != 3 || regs[0] != want[0] || regs[1] != want[1] || regs[2] != want[2] {
		t.Errorf("registrations = %+v %v", regs, err)
	}
	if (*auth)[0] != "/live " || (*auth)[1] != "/repos Bearer gh-tok" {
		t.Errorf("auth = %q", *auth)
	}
	if w.OwnerType() != typeUser {
		t.Errorf("owner type = %q", w.OwnerType())
	}
	w2, _ := readsWorker(t, map[string]any{})
	if _, err := w2.Live(context.Background()); op.Code(err) != op.CodeWorkerError {
		t.Errorf("live err = %v", err)
	}
	if _, err := w2.Registrations(context.Background()); op.Code(err) != op.CodeWorkerError {
		t.Errorf("repos err = %v", err)
	}
	if _, err := w2.HostStatus(context.Background(), "k"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("status err = %v", err)
	}
}

func TestTimeOf(t *testing.T) {
	for raw, want := range map[string]string{`1764583200000`: "2025-12-01T10:00:00Z", `"2025-12-01T10:00:00Z"`: "2025-12-01T10:00:00Z", `"x"`: "", `true`: "", `-5`: ""} {
		if got := timeOf(json.RawMessage(raw)); got != want {
			t.Errorf("%s = %q", raw, got)
		}
	}
}
