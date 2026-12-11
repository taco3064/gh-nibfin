package op

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Error codes. A code names the original cause; callers that add context keep
// the innermost code.
const (
	CodeInvalidRepo          = "invalid_repo"
	CodeRepoUnresolved       = "repo_unresolved"
	CodeConfirmationRequired = "confirmation_required"
	CodeCancelled            = "cancelled"
	CodeInvalidArgument      = "invalid_argument"
	CodeWorkflowsUnreadable  = "workflows_unreadable"
	CodeImageUnresolved      = "image_unresolved"
	CodeImageUnverified      = "image_unverified"
	CodePodmanMissing        = "podman_missing"
	CodeMachineMissing       = "machine_missing"
	CodeMachineStartFailed   = "machine_start_failed"
	CodeUnsupportedHost      = "unsupported_host"
	CodePodmanFailed         = "podman_failed"
	CodeLoginFailed          = "login_failed"
	CodeLoginCheckFailed     = "login_check_failed"
	CodeNotLoggedIn          = "not_logged_in"
	CodeRepoUnreadable       = "repo_unreadable"
	CodeRepoWriteFailed      = "repo_write_failed"
	CodeNotFound             = "not_found"
	CodeLabelMissing         = "label_missing"
	CodeGitHubError          = "github_error"
	CodeAuthUnavailable      = "auth_unavailable"
	// CodeLoginNeeded is a provider login that a person has to make in their
	// own terminal, reported by a command told never to prompt.
	CodeLoginNeeded          = "login_needed"
	CodeNotApplied           = "not_applied"
	CodeNoStations           = "no_stations"
	CodeGitHubAPIFailed      = "github_api_failed"
	CodeStationInstallFailed = "station_install_failed"
	CodeStationMissing       = "station_missing"
	CodeStationRemoveFailed  = "station_remove_failed"
	// CodeAutostartFailed is a refused autostart entry registration or
	// removal, a launchctl failure, or a .wslconfig gh nibfin cannot edit.
	CodeAutostartFailed = "autostart_failed"
	// CodeMachineStopped marks a status part not read because the podman
	// machine is stopped; status never starts it.
	CodeMachineStopped = "machine_stopped"
	// CodeScopeMissing is a gh login without a scope the command needs.
	CodeScopeMissing = "scope_missing"
	// CodeListenFailed is a Dashboard server that cannot listen on or keep
	// serving its port.
	CodeListenFailed = "listen_failed"
	// CodeForbiddenHost and CodeForbiddenOrigin are Dashboard requests whose
	// Host or Origin header is not exactly the server's own.
	CodeForbiddenHost   = "forbidden_host"
	CodeForbiddenOrigin = "forbidden_origin"
	// CodeProofInvalid is a Dashboard session exchange with a wrong, missing
	// or already used session proof.
	CodeProofInvalid = "proof_invalid"
	// CodeSessionRequired is a Dashboard API request without the session.
	CodeSessionRequired = "session_required"
	// CodeOperationRunning is a Dashboard apply refused while another runs.
	CodeOperationRunning = "operation_running"
	// CodeNotOrgAdmin is setup --org by a caller who is not an active admin
	// of the organization.
	CodeNotOrgAdmin = "not_org_admin"
	// CodeWorkerError is a Nibfin Worker endpoint that refused or failed;
	// the message carries the Worker's own code.
	CodeWorkerError = "worker_error"
	// CodeWorkerMissing is a read that needs the Nibfin Worker when there is
	// no Worker data or no host key to read it with.
	CodeWorkerMissing = "worker_missing"
	// CodeWorkerQuotaExceeded is a used-up Cloudflare daily limit of the
	// Nibfin Worker; the message says when it recovers.
	CodeWorkerQuotaExceeded = "worker_quota_exceeded"
	// CodeAppNotInstalled is an account or repository the Nibfin App does not
	// cover; the message carries the install link.
	CodeAppNotInstalled = "app_not_installed"
	// CodeHostLogMissing is a job log nibfin-host does not have: an unknown
	// job, or one older than the 7 days nibfin-host keeps logs.
	CodeHostLogMissing = "host_log_missing"
	// CodeHostMissing is a read that needs the gh user's nibfin-host on this
	// host, such as the Nibfin job records the host key reads, when this host
	// has none.
	CodeHostMissing = "host_missing"
)

// Error is an error with a machine-readable cause code.
type Error struct {
	Code string
	Err  error
	// Command is the command line the person has to run in their own
	// terminal to fix the cause, such as a privileged command; "" when none.
	Command string
	// Plan is the plan the failed command computed, when it got that far.
	Plan *Plan
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Code
	}
	return e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// MarshalJSON renders the error as {"code","message"} and, when set, "plan"
// and "command". The command and plan are those of the innermost error in the
// chain that has one.
func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Plan    *Plan  `json:"plan,omitempty"`
		Command string `json:"command,omitempty"`
	}{Code(e), e.Error(), PlanOf(e), CommandOf(e)})
}

// ErrorWithCommand builds a coded error that also carries the command line a
// person has to run in their own terminal. The message stays as formatted.
func ErrorWithCommand(code, command, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...), Command: command}
}

// CommandOf returns the command of the innermost error in err's chain that
// has one, or "".
func CommandOf(err error) string {
	cmd := ""
	for err != nil {
		var e *Error
		if !errors.As(err, &e) {
			break
		}
		if e.Command != "" {
			cmd = e.Command
		}
		err = e.Err
	}
	return cmd
}

// PlanOf returns the plan of the innermost error in err's chain that has
// one, or nil.
func PlanOf(err error) *Plan {
	var plan *Plan
	for err != nil {
		var e *Error
		if !errors.As(err, &e) {
			break
		}
		if e.Plan != nil {
			plan = e.Plan
		}
		err = e.Err
	}
	return plan
}

// WithPlan returns err carrying plan, unless it already carries one. The code
// and message do not change.
func WithPlan(err error, plan Plan) error {
	if err == nil || PlanOf(err) != nil {
		return err
	}
	return &Error{Code: Code(err), Err: err, Plan: &plan}
}

// Wrap returns err with the given code. If err already carries a code, that
// innermost code is kept and only the context is added.
func Wrap(code string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Code: code, Err: err}
}

// Errorf builds a coded error from a format string; %w keeps the wrapped cause.
func Errorf(code, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// Code returns the innermost cause code in err's chain, or "" when none.
func Code(err error) string {
	code := ""
	for err != nil {
		var e *Error
		if !errors.As(err, &e) {
			break
		}
		code = e.Code
		err = e.Err
	}
	return code
}

// AsError returns err as an *Error carrying its innermost code. An error
// without a code gets the code "error".
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	code := Code(err)
	if code == "" {
		code = "error"
	}
	return &Error{Code: code, Err: err}
}

// ErrAuthNeeded says that a person has to authorize the Nibfin App and that
// the caller gave no way to reach one.
var ErrAuthNeeded = Errorf(CodeAuthUnavailable, "authorization needed: authorize the Nibfin App with a device code, for example with gh nibfin setup")
