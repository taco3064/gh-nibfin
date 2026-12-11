package repair

import (
	"regexp"
	"strings"
)

// jobIDPattern is a nibfin-host job id: a UUID.
var jobIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// fenceOpen opens a fenced block.
var fenceOpen = regexp.MustCompile("^(`{3,})[^`]*$")

// ValidJobID reports whether id is a nibfin-host job id (a UUID).
func ValidJobID(id string) bool { return jobIDPattern.MatchString(id) }

// RunJob is the job id a Core comment names in its `- Run: job <id>` line
// (Proposal R4.59), lowercased. Only lines outside fenced blocks count, so a
// quoted failure message cannot supply an id. A line that names an Actions
// URL, "unknown" or a malformed id names no job.
func RunJob(body string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if m := fenceOpen.FindStringSubmatch(l); m != nil {
			end := i + 1
			for end < len(lines) && lines[end] != m[1] {
				end++
			}
			i = end
			continue
		}
		v, ok := strings.CutPrefix(strings.TrimSpace(l), "- Run: ")
		if !ok {
			v, ok = strings.CutPrefix(strings.TrimSpace(l), "Run: ")
		}
		if !ok {
			continue
		}
		id, ok := strings.CutPrefix(strings.TrimSpace(v), "job ")
		if ok && ValidJobID(strings.TrimSpace(id)) {
			return strings.ToLower(strings.TrimSpace(id)), true
		}
	}
	return "", false
}
