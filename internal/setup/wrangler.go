package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// providerCloudflare and providerGitHub name setup's interactive steps; the
// Cloudflare login's read-back item is login:cloudflare.
const (
	providerCloudflare = "cloudflare"
	providerGitHub     = "github"
)

// env is the environment of every wrangler step once the account is known.
func (s *setup) env() []string {
	if s.cf == nil || s.cf.account == "" {
		return nil
	}
	return []string{accountEnv + "=" + s.cf.account}
}

// signIn runs the Cloudflare device login in the container b, reads its
// token and picks the account. The client is returned also when only the
// account pick fails.
func signIn(ctx context.Context, b box, t *op.Terminal, ia op.Interactor) (*cloudflare, error) {
	if err := cfLogin(ctx, b, t, ia); err != nil {
		return nil, err
	}
	token, err := cfToken(ctx, b)
	if err != nil {
		return nil, err
	}
	cf := &cloudflare{token: token}
	return cf, cf.pickAccount(ctx)
}

// cfLogin runs wrangler's device login in the container b: attached to the
// TTY t, or with its URL and code turned into steps for ia. wrangler's own
// polling of the device grant is the only wait.
func cfLogin(ctx context.Context, b box, t *op.Terminal, ia op.Interactor) error {
	argv := []string{"wrangler", "login", "--device", "--browser=false"}
	empty := &bytes.Buffer{}
	if t != nil {
		if err := b.run(ctx, command{argv: argv, term: t}); err != nil {
			return childError(ctx, err, empty, op.CodeCloudflareLoginFailed, "wrangler login")
		}
		return nil
	}
	sc := &deviceScanner{emit: ia.Step}
	err := b.run(ctx, command{argv: argv, stdout: sc, stderr: sc})
	if err != nil {
		err = childError(ctx, err, empty, op.CodeCloudflareLoginFailed, "wrangler login")
		ia.Step(op.LoginStep{Provider: providerCloudflare, Kind: op.StepFailed, Message: err.Error()})
		return err
	}
	ia.Step(op.LoginStep{Provider: providerCloudflare, Kind: op.StepSucceeded, Message: "Cloudflare sign-in finished"})
	return nil
}

var (
	ansiPattern   = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	urlPattern    = regexp.MustCompile(`https://[^\s"'<>]+`)
	devicePattern = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`)
)

// maxScan bounds the unterminated output the scanner keeps.
const maxScan = 64 << 10

// deviceScanner turns wrangler's device login output into an open_url and
// a device_code step. Only complete lines are read, so a URL split across chunks is
// seen whole. The output itself is never returned or logged.
type deviceScanner struct {
	emit    func(op.LoginStep)
	tail    []byte
	sawURL  bool
	sawCode bool
}

func (d *deviceScanner) Write(b []byte) (int, error) {
	d.tail = append(d.tail, b...)
	for {
		i := bytes.IndexAny(d.tail, "\r\n")
		if i < 0 {
			break
		}
		d.line(string(d.tail[:i]))
		d.tail = d.tail[i+1:]
	}
	if len(d.tail) > maxScan {
		d.tail = append([]byte(nil), d.tail[len(d.tail)-maxScan:]...)
	}
	return len(b), nil
}

func (d *deviceScanner) line(raw string) {
	l := ansiPattern.ReplaceAllString(raw, "")
	if !d.sawURL {
		if u := urlPattern.FindString(l); u != "" {
			d.sawURL = true
			d.emit(op.LoginStep{Provider: providerCloudflare, Kind: op.StepOpenURL, URL: u, Message: "open this URL and approve the Cloudflare sign-in"})
		}
	}
	if !d.sawCode {
		if c := devicePattern.FindString(l); c != "" {
			d.sawCode = true
			d.emit(op.LoginStep{Provider: providerCloudflare, Kind: op.StepDeviceCode, Code: c, Message: "check that Cloudflare shows this code"})
		}
	}
}

// cfToken reads the token of the login in b. It stays in memory and is used
// only for Cloudflare's API.
func cfToken(ctx context.Context, b box) (string, error) {
	var out, stderr bytes.Buffer
	err := b.run(ctx, command{argv: []string{"wrangler", "auth", "token", "--json"}, stdout: &out, stderr: &stderr})
	if err != nil {
		return "", childError(ctx, err, &stderr, op.CodeCloudflareLoginFailed, "wrangler auth token")
	}
	raw := out.Bytes()
	if i := bytes.IndexByte(raw, '{'); i >= 0 {
		raw = raw[i:]
	}
	var t struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &t) != nil || strings.TrimSpace(t.Token) == "" {
		return "", op.Errorf(op.CodeCloudflareLoginFailed, "wrangler auth token returned no token")
	}
	return strings.TrimSpace(t.Token), nil
}

// putSecret writes one Worker secret; the value goes through stdin only.
func (s *setup) putSecret(ctx context.Context, name, value string) error {
	var stderr bytes.Buffer
	err := s.box.run(ctx, command{
		argv:   []string{"wrangler", "secret", "put", name, "--name", s.owner.workerName()},
		env:    s.env(),
		stdin:  strings.NewReader(value),
		stdout: io.Discard,
		stderr: &stderr,
	})
	if err != nil {
		return childError(ctx, err, &stderr, op.CodeWorkerDeployFailed, "wrangler secret put "+name)
	}
	return nil
}

// deployScript deploys the Worker from a writable copy of the bundle. With
// "secrets" it first writes stdin, the secrets JSON, to the tmpfs with only
// the container user able to read it, hands it to wrangler and removes it
// however wrangler ends. Its arguments: the mode, the bundle directory, the
// secrets directory, then wrangler deploy's arguments.
const deployScript = `set -eu
umask 077
mode=$1 src=$2 dir=$3
shift 3
work=$(mktemp -d)
cp -R "$src"/. "$work"/
cd "$work"
if [ "$mode" = secrets ]; then
  f="$dir/deploy-secrets.json"
  trap 'rm -f "$f"' EXIT
  cat > "$f"
  wrangler deploy "$@" --secrets-file "$f"
else
  wrangler deploy "$@"
fi
`

// deploy deploys the Worker with its vars. With secrets, the code and both
// secrets land in one deployment; without, the existing secrets are kept.
func (s *setup) deploy(ctx context.Context, vars map[string]string, secrets map[string]string) error {
	mode := "keep"
	var stdin io.Reader
	if secrets != nil {
		b, err := json.Marshal(secrets)
		if err != nil {
			return op.Wrap(op.CodeWorkerDeployFailed, err)
		}
		mode, stdin = "secrets", bytes.NewReader(b)
	}
	argv := []string{"sh", "-c", deployScript, "sh", mode, image.WorkerDir, secretsDir,
		"--no-bundle", "--name", s.owner.workerName()}
	for _, k := range []string{varOwner, varOwnerID, varOwnerType, varClientID, varSlug} {
		if vars[k] != "" {
			argv = append(argv, "--var", k+":"+vars[k])
		}
	}
	var stderr bytes.Buffer
	err := s.box.run(ctx, command{argv: argv, env: s.env(), stdin: stdin, stdout: io.Discard, stderr: &stderr})
	if err != nil {
		return childError(ctx, err, &stderr, op.CodeWorkerDeployFailed, "wrangler deploy")
	}
	return nil
}
