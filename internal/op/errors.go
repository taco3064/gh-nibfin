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
	CodeInvalidTemplateInput = "invalid_template_input"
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
	CodeNotInitialized       = "not_initialized"
	CodeRepoUnreadable       = "repo_unreadable"
	CodeRepoWriteFailed      = "repo_write_failed"
	CodeNotFound             = "not_found"
	CodeLabelMissing         = "label_missing"
	CodeGitHubError          = "github_error"
	CodeAuthUnavailable      = "auth_unavailable"
	CodeNotApplied           = "not_applied"
	CodeNoRunners            = "no_runners"
	CodeRunnerRepoConflict   = "runner_repo_conflict"
	CodeGitHubAPIFailed      = "github_api_failed"
	CodeRunnerDownloadFailed = "runner_download_failed"
	CodeRunnerInstallFailed  = "runner_install_failed"
	CodeRunnerMissing        = "runner_missing"
	CodeRunnerRemoveFailed   = "runner_remove_failed"
	// CodeAutostartFailed is a refused autostart entry registration or
	// removal, a launchctl failure, or a .wslconfig gh nibfin cannot edit.
	CodeAutostartFailed = "autostart_failed"
	// CodeMachineStopped marks a status part not read because the podman
	// machine is stopped; status never starts it.
	CodeMachineStopped = "machine_stopped"
	// CodeScopeMissing is a gh login without a scope the command needs.
	CodeScopeMissing = "scope_missing"
	// CodeRunnerRepoNotAdmin is a peer init from a host whose Runners serve a
	// repository where the current gh login is not admin.
	CodeRunnerRepoNotAdmin = "runner_repo_not_admin"
	// CodeSSHKeyMissing is a runner request without a local SSH private key
	// (ssh-ed25519 or ssh-rsa) whose public key is on the user's GitHub
	// account.
	CodeSSHKeyMissing = "ssh_key_missing"
	// CodeSSHKeyLocked is a passphrase-protected SSH key that cannot be
	// unlocked: no terminal to ask on, or three wrong passphrases.
	CodeSSHKeyLocked = "ssh_key_locked"
	// CodeRunnerRequestRefused is a runner request the user may not make
	// (no write access) or that the request workflow refused.
	CodeRunnerRequestRefused = "runner_request_refused"
	// CodeRunnerRequestTimeout is a runner request with no answer in time.
	CodeRunnerRequestTimeout = "runner_request_timeout"
	// CodeRunnerRequestFailed is a request Issue closed without an answer,
	// a malformed answer or one that does not decrypt.
	CodeRunnerRequestFailed = "runner_request_failed"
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
	// CodeCloudflareLoginFailed is a wrangler device login, or the read of
	// its token, that did not succeed.
	CodeCloudflareLoginFailed = "cloudflare_login_failed"
	// CodeCloudflareAccountAmbiguous is a Cloudflare login that sees several
	// accounts when CLOUDFLARE_ACCOUNT_ID does not pick one of them.
	CodeCloudflareAccountAmbiguous = "cloudflare_account_ambiguous"
	// CodeCloudflareAPIFailed is a refused Cloudflare API call; the message
	// carries Cloudflare's own error code.
	CodeCloudflareAPIFailed = "cloudflare_api_failed"
	// CodeAppManifestFailed is a GitHub App manifest flow whose callback or
	// code conversion failed.
	CodeAppManifestFailed = "app_manifest_failed"
	// CodeWorkerDeployFailed is a wrangler deploy or secret write that
	// failed; the message keeps wrangler's error output.
	CodeWorkerDeployFailed = "worker_deploy_failed"
	// CodeWorkerError is a Nibfin Worker endpoint that refused or failed;
	// the message carries the Worker's own code.
	CodeWorkerError = "worker_error"
	// CodeAppKeyLost is a Nibfin App whose private key no Worker holds any
	// more: it cannot be restored, so the App must be deleted and set up
	// again.
	CodeAppKeyLost = "app_key_lost"
	// CodeWorkerMissing is a command that needs the current account's Nibfin
	// Worker when the Cloudflare account has none: no workers.dev subdomain,
	// no Worker nibfin-<user id>, or a Worker that records no App.
	CodeWorkerMissing = "worker_missing"
	// CodeNotOrgMember is runner add --org by a caller who is not an active
	// member of the organization.
	CodeNotOrgMember = "not_org_member"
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
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Code
	}
	return e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// MarshalJSON renders the error as {"code","message"}.
func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{Code(e), e.Error()})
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
