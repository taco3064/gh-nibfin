package repair

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzParseChoice(f *testing.F) {
	applied, err := os.ReadFile(filepath.Join("testdata", "choice-applied.md"))
	if err != nil {
		f.Fatal(err)
	}
	const state = "<!-- nibfin:choice-state for=0123456789abcdef comment=7 status=chosen -->"
	for _, s := range []string{
		string(applied),
		state,
		ChoiceMarker + "\n" + state + "\n- Not applied: x\n",
		strings.ReplaceAll(ChoiceMarker+"\n"+state+"\n- Not applied: a\n### Decision\n- Not applied: b\n", "\n", "\r\n"),
		"<!-- nibfin:choice-state for=0123 comment=7 status=chosen -->",
		"<!-- nibfin:choice-state for=0123456789abcdef option=0 comment=7 status=chosen -->",
		"<!-- nibfin:choice-state for=0123456789abcdef comment=7 status=done -->",
		state + "\n### Suggested options\n- Not applied: late\n",
		state + "\n- Not applied:    \n- Not applied: \t y \t\n",
		"", ChoiceMarker, "random text\n\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body string) {
		ch, ok := ParseChoice(body)
		if !ok {
			if ch.Status != "" || ch.NotApplied != nil {
				t.Fatalf("not ok but %+v", ch)
			}
			return
		}
		switch ch.Status {
		case ChoiceChosen, ChoiceApplying, ChoiceApplied, ChoiceDropped:
		default:
			t.Fatalf("status %q", ch.Status)
		}
		if ch.NotApplied == nil {
			t.Fatal("nil NotApplied")
		}
		for _, l := range ch.NotApplied {
			if l == "" || l != strings.TrimSpace(l) {
				t.Fatalf("entry %q", l)
			}
		}
	})
}
