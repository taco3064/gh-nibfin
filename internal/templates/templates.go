// Package templates holds what gh nibfin still knows about workflow files in a
// repository: the names of the old Nibfin workflow files, which init's cleanup
// PR deletes; the detection of the CI jobs the default branch ruleset requires;
// and the readers of the old Job workflow's image pin, which status and the
// login use.
package templates

import "path"

// Dir is where workflow files are in a repository.
const Dir = ".github/workflows"

// OldWorkflows returns the paths in a repository of the workflow files older
// versions of Nibfin wrote there, in a fixed order.
func OldWorkflows() []string {
	names := []string{"nibfin-issue.yml", "nibfin-shared-runner.yml", "nibfin-job.yml", "nibfin-runner-request.yml"}
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = path.Join(Dir, name)
	}
	return out
}
