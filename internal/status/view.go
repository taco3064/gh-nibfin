package status

import "github.com/taco3064/gh-nibfin/internal/op"

// PersonView and RepoView declare the top-level keys of the two status
// Results, with the Go type of each value. ReadBack builds the Result as an
// op.Result map with exactly these keys; they are the source of the
// published JSON Schema (Schema). omitempty and omitzero mark the keys
// ReadBack sets only sometimes: on one of the two paths (NibfinReport), or
// only when they are known.

// PersonView is the Result of status without a repository.
type PersonView struct {
	// SchemaVersion is SchemaVersion.
	SchemaVersion    int           `json:"schemaVersion"`
	Nibfin           NibfinReport  `json:"nibfin"`
	Host             op.HostReport `json:"host"`
	LatestImage      LatestImage   `json:"latestImage"`
	GitHubHost       string        `json:"githubHost"`
	User             string        `json:"user,omitempty"`
	UserError        *op.Error     `json:"userError,omitempty"`
	Repos            []RepoIssues  `json:"repos"`
	Truncated        bool          `json:"truncated"`
	IssuesError      *op.Error     `json:"issuesError,omitempty"`
	NibfinRepos      []NibfinRepo  `json:"nibfinRepos"`
	NibfinReposError *op.Error     `json:"nibfinReposError,omitempty"`
}

// RepoView is the Result of status with a repository. Image and NibfinRun
// are the earlier path's; Registered, Registration, RegisteredError,
// LastJob and LastJobError the Worker path's (Proposal R5.49).
type RepoView struct {
	SchemaVersion    int           `json:"schemaVersion"`
	Nibfin           NibfinReport  `json:"nibfin"`
	Host             op.HostReport `json:"host"`
	LatestImage      LatestImage   `json:"latestImage"`
	Repo             string        `json:"repo"`
	Image            RepoImage     `json:"image,omitzero"`
	Issues           []Issue       `json:"issues"`
	IssuesError      *op.Error     `json:"issuesError,omitempty"`
	NibfinRun        NibfinRun     `json:"nibfinRun,omitzero"`
	Permission       *string       `json:"permission"`
	PermissionError  *op.Error     `json:"permissionError,omitempty"`
	Registered       *bool         `json:"registered,omitempty"`
	Registration     *Registration `json:"registration,omitempty"`
	RegisteredError  *op.Error     `json:"registeredError,omitempty"`
	LastJob          *WorkerRecord `json:"lastJob,omitempty"`
	LastJobError     *op.Error     `json:"lastJobError,omitempty"`
	NibfinRepos      []NibfinRepo  `json:"nibfinRepos"`
	NibfinReposError *op.Error     `json:"nibfinReposError,omitempty"`
}
