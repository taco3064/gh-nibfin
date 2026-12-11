package repair

import (
	"regexp"
	"strings"
)

// ChoiceMarker is the marker of the choice comment, where Core stores the
// decision it took from a repair record's answers and how applying it went
// (nibfin-core src/stages/choice.ts, "Chosen option" in src/stages/README.md).
const ChoiceMarker = "<!-- nibfin:choice -->"

// choiceState is Core's state line of a choice comment, unchanged.
var choiceState = regexp.MustCompile(`^<!-- nibfin:choice-state for=([0-9a-f]{16})(?: option=([1-9][0-9]*))? ` +
	`comment=([1-9][0-9]*) status=(chosen|applying|applied|dropped) -->$`)

// Choice statuses, Core's.
const (
	ChoiceChosen   = "chosen"
	ChoiceApplying = "applying"
	ChoiceApplied  = "applied"
	ChoiceDropped  = "dropped"
)

// Choice is what a choice comment says about applying a decision.
type Choice struct {
	// Status is chosen, applying, applied or dropped.
	Status string
	// NotApplied are the parts Core could not apply and left for a person
	// (a label, CI, closing), one line each.
	NotApplied []string
}

// ParseChoice reads a choice comment body (the marker line optional): its
// state line, then the "- Not applied: " lines of the header. The header
// ends at the first "### " section, so the decision's own text, which Core
// quotes last, cannot add a line. A body without a valid state line is no
// choice.
func ParseChoice(body string) (Choice, bool) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if lines[0] == ChoiceMarker {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return Choice{}, false
	}
	m := choiceState.FindStringSubmatch(lines[0])
	if m == nil {
		return Choice{}, false
	}
	ch := Choice{Status: m[4], NotApplied: []string{}}
	for _, l := range lines[1:] {
		if strings.HasPrefix(l, "### ") {
			break
		}
		if v, ok := strings.CutPrefix(l, "- Not applied: "); ok {
			if v = strings.TrimSpace(v); v != "" {
				ch.NotApplied = append(ch.NotApplied, v)
			}
		}
	}
	return ch, true
}
