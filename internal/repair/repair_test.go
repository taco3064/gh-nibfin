package repair

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseChoice(t *testing.T) {
	body := fixture(t, "choice-applied.md")
	ch, ok := ParseChoice(body)
	want := Choice{Status: ChoiceApplied, NotApplied: []string{"add the `pause` label", "close the Issue"}}
	if !ok || !reflect.DeepEqual(ch, want) {
		t.Fatalf("ParseChoice = %+v %v", ch, ok)
	}
	if ch, ok := ParseChoice(strings.ReplaceAll(body, "\n", "\r\n")); !ok || !reflect.DeepEqual(ch, want) {
		t.Fatalf("CRLF ParseChoice = %+v %v", ch, ok)
	}
	// Without the marker line, and for another status.
	noMarker := strings.TrimPrefix(body, ChoiceMarker+"\n")
	if ch, ok := ParseChoice(strings.Replace(noMarker, "status=applied", "status=chosen", 1)); !ok || ch.Status != ChoiceChosen {
		t.Fatalf("chosen = %+v %v", ch, ok)
	}
	for name, b := range map[string]string{
		"no state line":  ChoiceMarker + "\n- Not applied: x",
		"unknown status": strings.Replace(body, "status=applied", "status=done", 1),
		"empty":          "",
	} {
		if ch, ok := ParseChoice(b); ok {
			t.Errorf("%s: ParseChoice = %+v", name, ch)
		}
	}
}

// fakeAPI serves events and comments pages of 100; fail names the part whose
// read fails.
type fakeAPI struct {
	events, comments []map[string]any
	fail             string
}

func (f *fakeAPI) get(_ context.Context, p string, v any) error {
	list, part := f.events, "events"
	if strings.Contains(p, "/comments?") {
		list, part = f.comments, "comments"
	}
	if f.fail == part {
		return errors.New("boom")
	}
	page, _ := strconv.Atoi(p[strings.LastIndex(p, "=")+1:])
	from := min((page-1)*perPage, len(list))
	b, err := json.Marshal(list[from:min(from+perPage, len(list))])
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func labeled(actor int64, at string) map[string]any {
	return map[string]any{"event": "labeled", "created_at": at, "actor": map[string]any{"id": actor}, "label": map[string]any{"name": "pending"}}
}

func comment(id, actor int64, body, at string) map[string]any {
	return map[string]any{"id": id, "user": map[string]any{"id": actor}, "body": body, "created_at": at,
		"html_url": fmt.Sprintf("https://github.com/o/r/issues/7#issuecomment-%d", id)}
}

func TestReadChoice(t *testing.T) {
	const core = 99
	choice := fixture(t, "choice-applied.md")
	read := func(f *fakeAPI) (*Comment, error) {
		return ReadChoice(context.Background(), f.get, "repos/o/r/issues/7")
	}
	f := &fakeAPI{events: []map[string]any{}, comments: []map[string]any{}}
	// The actor of the latest pending label, across pages and out of order,
	// and that actor's oldest choice comment, across pages.
	for i := 0; i < perPage; i++ {
		f.events = append(f.events, map[string]any{"event": "commented", "created_at": "2026-11-01T00:00:00Z"})
		f.comments = append(f.comments, comment(int64(1000+i), core, "no marker", "2026-11-01T00:00:00Z"))
	}
	f.events = append(f.events, labeled(core, "2026-11-28T00:00:00Z"), labeled(6, "2026-11-27T00:00:00Z"))
	f.comments = append(f.comments,
		comment(1, 6, choice, "2026-11-28T00:30:00Z"),
		comment(3, core, choice, "2026-11-28T02:10:00Z"),
		comment(2, core, choice, "2026-11-28T02:00:00Z"))
	got, err := read(f)
	if err != nil || got == nil || got.ID != 2 || got.URL != "https://github.com/o/r/issues/7#issuecomment-2" {
		t.Fatalf("ReadChoice = %+v %v", got, err)
	}
	// Only the account that added pending writes the choice comment.
	f.comments = []map[string]any{comment(1, 6, choice, "2026-11-28T00:30:00Z")}
	if got, err := read(f); got != nil || err != nil {
		t.Fatalf("look-alike choice = %+v %v", got, err)
	}
	for _, part := range []string{"events", "comments"} {
		f.fail = part
		if _, err := read(f); err == nil || !strings.Contains(err.Error(), "read the "+part) {
			t.Errorf("%s: %v", part, err)
		}
	}
	// Without a pending label event no comment is read.
	f = &fakeAPI{fail: "comments"}
	if got, err := read(f); got != nil || err != nil {
		t.Errorf("no event = %+v %v", got, err)
	}
}
