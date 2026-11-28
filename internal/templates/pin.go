package templates

import "regexp"

// JobFile is the execution set's Job workflow; its IMAGE_REF line is the
// image the repository's Jobs run.
const JobFile = Dir + "/nibfin-job.yml"

var (
	// ImageRefLine matches one IMAGE_REF line of the Job workflow; its
	// group is the value.
	ImageRefLine = regexp.MustCompile(`(?m)^\s*IMAGE_REF:\s*(\S+)\s*$`)
	// ImagePattern is the only image reference a pin may hold: the official
	// image by digest.
	ImagePattern = regexp.MustCompile(`^ghcr\.io/taco3064/nibfin@sha256:[0-9a-f]{64}$`)
)

// ImageRefs returns the value of every IMAGE_REF line of a Job workflow, in
// file order.
func ImageRefs(job []byte) []string {
	var out []string
	for _, m := range ImageRefLine.FindAllSubmatch(job, -1) {
		out = append(out, string(m[1]))
	}
	return out
}
