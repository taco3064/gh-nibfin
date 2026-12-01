package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// live streams the Watch events as Server-Sent Events: each event is one
// "data: <json>" frame. The session travels in the X-Nibfin-Session header,
// which ServeHTTP checks, never in the URL; the page reads the stream with
// fetch, since EventSource cannot send headers. A session has one stream: a
// new one ends the one before. The stream ends when the page leaves or the
// server stops.
func (s *server) live(w http.ResponseWriter, r *http.Request) {
	if s.o.Watch == nil {
		writeError(w, http.StatusNotFound, op.Errorf(op.CodeNotFound, "live updates are not available"))
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	s.mu.Lock()
	if s.liveCancel != nil {
		s.liveCancel()
	}
	s.liveID++
	id := s.liveID
	s.liveCancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.liveID == id {
			s.liveCancel = nil
		}
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	f := &frames{w: w, rc: http.NewResponseController(w)}
	f.flush()
	if err := s.o.Watch(ctx, f.send); err != nil && ctx.Err() == nil {
		f.send(map[string]any{"event": "error", "source": "status", "error": op.AsError(err)})
	}
}

// frames writes Server-Sent Events frames, flushing each one.
type frames struct {
	mu sync.Mutex
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (f *frames) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"event": "error", "source": "status", "error": op.AsError(err)})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// JSON has no raw newline, so one data line carries the whole event.
	_, _ = f.w.Write([]byte("data: "))
	_, _ = f.w.Write(b)
	_, _ = f.w.Write([]byte("\n\n"))
	_ = f.rc.Flush()
}

func (f *frames) flush() {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.rc.Flush()
}

// activity serves the Runner view's activity read: the full read, or with
// ?part=current the Runners' current Jobs only. It only reads.
func (s *server) activity(w http.ResponseWriter, r *http.Request) {
	if s.o.Activity == nil {
		writeError(w, http.StatusNotFound, op.Errorf(op.CodeNotFound, "Runner activity is not available"))
		return
	}
	part := r.URL.Query().Get("part")
	if part != "" && part != "current" {
		writeError(w, http.StatusBadRequest, op.Errorf(op.CodeInvalidArgument, "unknown activity part %q; use current or leave it out", part))
		return
	}
	v, err := s.o.Activity(r.Context(), part)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// cutHeader marks a job log whose beginning was cut to the size limit.
const cutHeader = "X-Nibfin-Log-Cut"

// jobLog serves one nibfin-host job's log (?id=<job id>) as plain text.
// The log holds agent output, so it is never served as HTML; the page shows
// it as text. It only reads.
func (s *server) jobLog(w http.ResponseWriter, r *http.Request) {
	if s.o.JobLog == nil {
		writeError(w, http.StatusNotFound, op.Errorf(op.CodeNotFound, "job logs are not available"))
		return
	}
	id := r.URL.Query().Get("id")
	if !op.ValidJobID(id) {
		writeError(w, http.StatusBadRequest, op.Errorf(op.CodeInvalidArgument, "the job id %q is not a UUID", id))
		return
	}
	text, cut, err := s.o.JobLog(r.Context(), id)
	switch {
	case err == nil:
	case op.Code(err) == op.CodeHostLogMissing:
		writeError(w, http.StatusNotFound, err)
		return
	case op.Code(err) == op.CodeInvalidArgument:
		writeError(w, http.StatusBadRequest, err)
		return
	default:
		writeError(w, http.StatusBadGateway, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	if cut {
		h.Set(cutHeader, "true")
		text = fmt.Sprintf("[the beginning of this log is cut: only its last %d KiB are shown]\n", op.MaxJobLog>>10) + text
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text))
}
