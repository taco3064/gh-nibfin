package dashboard

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// fakeWatch sends its scripted events, then waits for ctx or returns err.
type fakeWatch struct {
	mu      sync.Mutex
	events  []any
	err     error
	started chan int
	ended   chan int
	n       int
}

func newFakeWatch(events ...any) *fakeWatch {
	return &fakeWatch{events: events, started: make(chan int, 10), ended: make(chan int, 10)}
}

func (f *fakeWatch) watch(ctx context.Context, send func(any)) error {
	f.mu.Lock()
	f.n++
	n, events, err := f.n, f.events, f.err
	f.mu.Unlock()
	f.started <- n
	defer func() { f.ended <- n }()
	for _, e := range events {
		send(e)
	}
	if err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

func wait(t *testing.T, c chan int) int {
	t.Helper()
	select {
	case n := <-c:
		return n
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
		return 0
	}
}

// openLive starts GET /api/live and returns the response and a reader of
// its data frames.
func (h *harness) openLive(ctx context.Context) (*http.Response, func() map[string]any) {
	h.t.Helper()
	resp, err := http.DefaultClient.Do(h.request("GET", "/api/live", "", nil).WithContext(ctx))
	if err != nil {
		h.t.Fatal(err)
	}
	rd := bufio.NewReader(resp.Body)
	next := func() map[string]any {
		h.t.Helper()
		var data string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return nil
			}
			line = strings.TrimSuffix(line, "\n")
			if line == "" {
				break
			}
			d, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				h.t.Fatalf("frame line %q", line)
			}
			data += d
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			h.t.Fatalf("frame %q: %v", data, err)
		}
		return v
	}
	return resp, next
}

func TestLiveNeedsTheSession(t *testing.T) {
	fw := newFakeWatch()
	h := startFull(t, nil, fw.watch)
	status, body, _ := h.do("GET", "/api/live", "", nil)
	if status != http.StatusUnauthorized || errCode(t, body) != op.CodeSessionRequired {
		t.Errorf("no session: %d %s", status, body)
	}
	h.open()
	status, body, _ = h.do("GET", "/api/live?session="+h.session, "", map[string]string{SessionHeader: ""})
	if status != http.StatusUnauthorized {
		t.Errorf("session in the URL: %d %s", status, body)
	}
	if status, body, _ := h.do("GET", "/api/live", "", map[string]string{"Origin": "http://evil.example"}); status != http.StatusForbidden {
		t.Errorf("foreign origin: %d %s", status, body)
	}
	select {
	case <-fw.started:
		t.Error("Watch ran for a refused request")
	default:
	}
}

func TestLiveStreamsFrames(t *testing.T) {
	fw := newFakeWatch(
		map[string]any{"event": "snapshot", "at": "2026-11-25T10:00:00Z", "result": map[string]any{"user": "me"}},
		map[string]any{"event": "checked", "at": "2026-11-25T10:00:30Z"},
	)
	h := startFull(t, nil, fw.watch)
	h.open()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp, next := h.openLive(ctx)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("live: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	checkCommonHeaders(t, "live", resp.Header)
	if e := next(); e["event"] != "snapshot" || e["result"].(map[string]any)["user"] != "me" {
		t.Errorf("first = %v", e)
	}
	if e := next(); e["event"] != "checked" || e["at"] != "2026-11-25T10:00:30Z" {
		t.Errorf("second = %v", e)
	}
	// The page leaving ends Watch.
	cancel()
	resp.Body.Close()
	wait(t, fw.ended)
}

func TestLiveSecondStreamEndsTheFirst(t *testing.T) {
	fw := newFakeWatch(map[string]any{"event": "snapshot"})
	h := startFull(t, nil, fw.watch)
	h.open()
	r1, next1 := h.openLive(context.Background())
	defer r1.Body.Close()
	next1()
	if n := wait(t, fw.started); n != 1 {
		t.Fatalf("started %d", n)
	}
	r2, next2 := h.openLive(context.Background())
	defer r2.Body.Close()
	if n := wait(t, fw.ended); n != 1 {
		t.Errorf("ended %d first", n)
	}
	// The first response ends.
	if e := next1(); e != nil {
		t.Errorf("first stream still sends %v", e)
	}
	if e := next2(); e["event"] != "snapshot" {
		t.Errorf("second = %v", e)
	}
	// Ctrl-C ends the second, and Serve returns (checked by the cleanup).
	h.cancel()
	wait(t, fw.ended)
}

func TestLiveWatchErrorEndsWithAnErrorFrame(t *testing.T) {
	fw := newFakeWatch()
	fw.err = op.Errorf(op.CodeAuthUnavailable, "no gh login")
	h := startFull(t, nil, fw.watch)
	h.open()
	resp, next := h.openLive(context.Background())
	defer resp.Body.Close()
	e := next()
	if e["event"] != "error" || e["source"] != "status" || e["error"].(map[string]any)["code"] != op.CodeAuthUnavailable {
		t.Errorf("frame = %v", e)
	}
	if e := next(); e != nil {
		t.Errorf("after the error: %v", e)
	}
}

func TestLiveWithoutWatch(t *testing.T) {
	h := start(t)
	h.open()
	status, body, _ := h.do("GET", "/api/live", "", nil)
	if status != http.StatusNotFound || errCode(t, body) != op.CodeNotFound {
		t.Errorf("live: %d %s", status, body)
	}
}

func TestRunnerActivity(t *testing.T) {
	calls := 0
	parts := []string{}
	var fail error
	h := startFull(t, nil, nil, func(o *Options) {
		o.Activity = func(_ context.Context, part string) (any, error) {
			calls++
			parts = append(parts, part)
			if fail != nil {
				return nil, fail
			}
			return map[string]any{"from": "a", "to": "b", "runners": []any{}, "part": part}, nil
		}
	})
	if status, body, _ := h.do("GET", "/api/runner-activity", "", nil); status != http.StatusUnauthorized || errCode(t, body) != op.CodeSessionRequired {
		t.Errorf("no session: %d %s", status, body)
	}
	if status, body, _ := h.do("GET", "/api/runner-activity?part=current", "", nil); status != http.StatusUnauthorized || errCode(t, body) != op.CodeSessionRequired {
		t.Errorf("no session, current: %d %s", status, body)
	}
	h.open()
	if status, body, _ := h.do("GET", "/api/runner-activity", "", map[string]string{"Origin": "http://evil.example"}); status != http.StatusForbidden {
		t.Errorf("foreign origin: %d %s", status, body)
	}
	if status, body, _ := h.do("GET", "/api/runner-activity?part=current", "", map[string]string{"Origin": "http://evil.example"}); status != http.StatusForbidden {
		t.Errorf("foreign origin, current: %d %s", status, body)
	}
	if calls != 0 {
		t.Errorf("read for a refused request")
	}
	status, body, hdr := h.do("GET", "/api/runner-activity", "", nil)
	var got map[string]any
	if status != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got["from"] != "a" || got["part"] != "" {
		t.Errorf("activity: %d %s", status, body)
	}
	checkCommonHeaders(t, "activity", hdr)
	status, body, _ = h.do("GET", "/api/runner-activity?part=current", "", nil)
	if status != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got["part"] != "current" {
		t.Errorf("current activity: %d %s", status, body)
	}
	if status, body, _ := h.do("GET", "/api/runner-activity?part=history", "", nil); status != http.StatusBadRequest || errCode(t, body) != op.CodeInvalidArgument {
		t.Errorf("unknown part: %d %s", status, body)
	}
	if strings.Join(parts, ",") != ",current" {
		t.Errorf("parts = %q", parts)
	}
	if status, _, _ := h.do("POST", "/api/runner-activity", "", nil); status == http.StatusOK {
		t.Errorf("POST answered 200")
	}
	fail = op.Errorf(op.CodePodmanFailed, "boom")
	if status, body, _ := h.do("GET", "/api/runner-activity", "", nil); status != http.StatusBadGateway || errCode(t, body) != op.CodePodmanFailed {
		t.Errorf("failed read: %d %s", status, body)
	}
}

func TestRunnerActivityUnavailable(t *testing.T) {
	h := start(t)
	h.open()
	if status, body, _ := h.do("GET", "/api/runner-activity", "", nil); status != http.StatusNotFound || errCode(t, body) != op.CodeNotFound {
		t.Errorf("nil Activity: %d %s", status, body)
	}
}

func TestJobLog(t *testing.T) {
	const id = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"
	var ids []string
	var fail error
	cut := false
	h := startFull(t, nil, nil, func(o *Options) {
		o.JobLog = func(_ context.Context, got string) (string, bool, error) {
			ids = append(ids, got)
			if fail != nil {
				return "", false, fail
			}
			return "<script>alert(1)</script>\nstep 2\n", cut, nil
		}
	})
	if status, body, _ := h.do("GET", "/api/job-log?id="+id, "", nil); status != http.StatusUnauthorized || errCode(t, body) != op.CodeSessionRequired {
		t.Errorf("no session: %d %s", status, body)
	}
	h.open()
	if status, _, _ := h.do("GET", "/api/job-log?id="+id, "", map[string]string{"Origin": "http://evil.example"}); status != http.StatusForbidden {
		t.Errorf("foreign origin: %d", status)
	}
	for _, bad := range []string{"", "../x", id + "x", "0b8e6c1e4c1a4f6e9a392f1b6f0c9d11"} {
		if status, body, _ := h.do("GET", "/api/job-log?id="+bad, "", nil); status != http.StatusBadRequest || errCode(t, body) != op.CodeInvalidArgument {
			t.Errorf("%q: %d %s", bad, status, body)
		}
	}
	if len(ids) != 0 {
		t.Errorf("read for refused requests: %q", ids)
	}
	status, body, hdr := h.do("GET", "/api/job-log?id="+id, "", nil)
	if status != http.StatusOK || string(body) != "<script>alert(1)</script>\nstep 2\n" || hdr.Get("Content-Type") != "text/plain; charset=utf-8" || hdr.Get(cutHeader) != "" {
		t.Errorf("log: %d %q %v", status, body, hdr)
	}
	checkCommonHeaders(t, "job log", hdr)
	cut = true
	if _, body, hdr := h.do("GET", "/api/job-log?id="+id, "", nil); hdr.Get(cutHeader) != "true" || !strings.HasPrefix(string(body), "[the beginning of this log is cut") {
		t.Errorf("cut: %q %v", body, hdr)
	}
	for err, want := range map[error]int{
		op.Errorf(op.CodeHostLogMissing, "gone"): http.StatusNotFound,
		op.Errorf(op.CodeInvalidArgument, "bad"): http.StatusBadRequest,
		op.Errorf(op.CodeMachineStopped, "stop"): http.StatusBadGateway,
	} {
		fail = err
		if status, body, _ := h.do("GET", "/api/job-log?id="+id, "", nil); status != want || errCode(t, body) != op.Code(err) {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

func TestJobLogUnavailable(t *testing.T) {
	h := start(t)
	h.open()
	if status, body, _ := h.do("GET", "/api/job-log?id=0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11", "", nil); status != http.StatusNotFound || errCode(t, body) != op.CodeNotFound {
		t.Errorf("nil JobLog: %d %s", status, body)
	}
}
