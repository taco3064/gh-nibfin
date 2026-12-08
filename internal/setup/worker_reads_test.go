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

func TestWorkerHostStatusJobs(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	job := func(over map[string]any) map[string]any {
		j := map[string]any{"repo": "o/r", "issue": 5, "stage": "route", "state": "queued", "waiting": "EARLIER_JOB"}
		for k, v := range over {
			if v == "-" {
				delete(j, k)
			} else {
				j[k] = v
			}
		}
		return j
	}
	running := map[string]any{"stage": "deliver", "state": "running", "host": "laptop", "online": false, "waiting": "HOST_OFFLINE"}
	valid := []any{
		job(running),
		job(nil),
		job(map[string]any{"state": "running", "host": "desktop", "online": true, "waiting": "-"}),
		job(map[string]any{"issue": "-", "sha": sha, "waiting": "constructor"}),
		job(map[string]any{"state": "running", "host": "desktop", "online": true, "waiting": "LATER_CODE"}),
	}
	invalid := []any{
		nil, "text", job(map[string]any{"repo": "../x"}), job(map[string]any{"stage": "nap"}), job(map[string]any{"state": "done"}),
		job(map[string]any{"issue": "5"}), job(map[string]any{"issue": 0}), job(map[string]any{"issue": "-"}),
		job(map[string]any{"sha": sha}), job(map[string]any{"issue": 0, "sha": sha}), job(map[string]any{"issue": "-", "sha": "abc"}),
		job(map[string]any{"waiting": "-"}), job(map[string]any{"waiting": ""}), job(map[string]any{"waiting": "two words"}),
		job(map[string]any{"host": "laptop"}), job(map[string]any{"online": false}),
		job(map[string]any{"state": "running", "online": true}), job(map[string]any{"state": "running", "host": "bad host!", "online": true}),
		job(map[string]any{"state": "running", "host": "laptop"}), job(map[string]any{"state": "running", "host": "laptop", "online": "yes"}),
		job(map[string]any{"state": "running", "host": "laptop", "online": false, "waiting": "-"}),
	}
	diagnostic := func(repo, code, message any) map[string]any {
		return map[string]any{"repo": repo, "code": code, "message": message}
	}
	long := strings.Repeat("字", 200)
	diags := []any{
		diagnostic("o/r", "OFFLINE_REQUEUE_INVALID", "60 minutes apply."), diagnostic("o/s", "LATER_CODE", long),
		diagnostic("../x", "C", "m"), diagnostic("o/r", "", "m"), diagnostic("o/r", "C", "  "), diagnostic("o/r", "C", long+"x"),
		diagnostic("o/r", "C", "a\x1b[31mb"), diagnostic("o/r", "C", 7), nil,
	}
	w, _ := readsWorker(t, map[string]any{"/status": map[string]any{
		"hosts": []any{map[string]any{"name": "box", "online": true}}, "queued": 2, "running": 3,
		"jobs": append(append([]any{}, invalid...), valid...), "diagnostics": diags,
	}})
	st, err := w.HostStatus(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	if st.Invalid != 0 || len(st.Hosts) != 1 || st.InvalidItems != len(invalid)+len(diags)-2 {
		t.Errorf("counts = %d %d %d", st.Invalid, len(st.Hosts), st.InvalidItems)
	}
	got, _ := json.Marshal(st.Jobs)
	want, _ := json.Marshal([]WorkerJob{
		{Repo: "o/r", Issue: 5, Stage: "deliver", State: "running", Host: "laptop", Online: new(false), Waiting: "HOST_OFFLINE"},
		{Repo: "o/r", Issue: 5, Stage: "route", State: "queued", Waiting: "EARLIER_JOB"},
		{Repo: "o/r", Issue: 5, Stage: "route", State: "running", Host: "desktop", Online: new(true)},
		{Repo: "o/r", SHA: sha, Stage: "route", State: "queued", Waiting: "constructor"},
		{Repo: "o/r", Issue: 5, Stage: "route", State: "running", Host: "desktop", Online: new(true), Waiting: "LATER_CODE"},
	})
	if string(got) != string(want) {
		t.Errorf("jobs = %s\nwant %s", got, want)
	}
	if len(st.Diagnostics) != 2 || st.Diagnostics[0] != (WorkerDiagnostic{Repo: "o/r", Code: "OFFLINE_REQUEUE_INVALID", Message: "60 minutes apply."}) || st.Diagnostics[1].Message != long {
		t.Errorf("diagnostics = %+v", st.Diagnostics)
	}
}

// An earlier Worker sends no list; a list that is not an array is invalid.
func TestWorkerHostStatusLists(t *testing.T) {
	for _, tc := range []struct {
		name              string
		answer            map[string]any
		jobs, diagnostics bool
		invalid           int
	}{
		{"earlier Worker", map[string]any{"queued": 1}, false, false, 0},
		{"empty", map[string]any{"jobs": []any{}, "diagnostics": []any{}}, true, true, 0},
		{"jobs only", map[string]any{"jobs": []any{}}, true, false, 0},
		{"null", map[string]any{"jobs": nil, "diagnostics": nil}, false, false, 2},
		{"not arrays", map[string]any{"jobs": "none", "diagnostics": map[string]any{}}, false, false, 2},
	} {
		w, _ := readsWorker(t, map[string]any{"/status": tc.answer})
		st, err := w.HostStatus(context.Background(), "k")
		if err != nil || (st.Jobs != nil) != tc.jobs || (st.Diagnostics != nil) != tc.diagnostics || st.InvalidItems != tc.invalid || len(st.Jobs)+len(st.Diagnostics) != 0 {
			t.Errorf("%s: %+v %v", tc.name, st, err)
		}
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

// Verification slots are read from /status and /live when the Worker sends
// them, 0 for a negative number and nil when absent or not a number.
func TestWorkerVerificationSlots(t *testing.T) {
	host := func(name string, v any) map[string]any {
		h := map[string]any{"name": name, "online": true}
		if v != nil {
			h["verification"] = v
		}
		return h
	}
	w, _ := readsWorker(t, map[string]any{
		"/status": map[string]any{"verification": map[string]any{"total": 2, "busy": -1},
			"hosts": []any{host("a", 2), host("b", -3), host("c", nil), host("d", "two")}},
		"/live": map[string]any{"verification": map[string]any{"total": -2, "busy": 1}},
	})
	st, err := w.HostStatus(context.Background(), "k")
	if err != nil || st.Verification == nil || *st.Verification != (op.HostSlotCount{Total: 2}) || len(st.Hosts) != 4 || st.Invalid != 0 {
		t.Fatalf("status = %+v %v", st, err)
	}
	if a, b := st.Hosts[0].Verification, st.Hosts[1].Verification; a == nil || *a != 2 || b == nil || *b != 0 || st.Hosts[2].Verification != nil || st.Hosts[3].Verification != nil {
		t.Errorf("hosts = %+v", st.Hosts)
	}
	if l, err := w.Live(context.Background()); err != nil || l.Verification == nil || *l.Verification != (op.HostSlotCount{Busy: 1}) {
		t.Errorf("live = %+v %v", l, err)
	}
	for _, v := range []any{nil, "x", map[string]any{"total": 1}} {
		body := map[string]any{}
		if v != nil {
			body["verification"] = v
		}
		w, _ := readsWorker(t, map[string]any{"/status": body, "/live": body})
		st, err1 := w.HostStatus(context.Background(), "k")
		l, err2 := w.Live(context.Background())
		if err1 != nil || err2 != nil || st.Verification != nil || l.Verification != nil {
			t.Errorf("%v: %+v %+v %v %v", v, st.Verification, l.Verification, err1, err2)
		}
	}
}
