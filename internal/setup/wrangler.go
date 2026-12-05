package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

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
func (s *setup) env() []string { return s.cf.env() }

// env is the environment of every wrangler step once the account is known.
func (c *cloudflare) env() []string {
	if c == nil || c.account == "" {
		return nil
	}
	return []string{accountEnv + "=" + c.account}
}

// tokenEnv is wrangler's own variable for a Cloudflare API token, which
// setup and upgrade use instead of a device login when it is set in gh's
// environment (Proposal R5.92).
const tokenEnv = "CLOUDFLARE_API_TOKEN"

// envToken is the Cloudflare API token of gh's environment, "" when unset.
func envToken() string { return strings.TrimSpace(getenv(tokenEnv)) }

// tokenFile is where the API token waits in the container's tmpfs for the
// wrangler steps; it never reaches a disk and ends with the container.
const tokenFile = secretsDir + "/cloudflare-api-token"

// tokenStoreScript writes stdin, the API token, to tokenFile readable by
// the container user only.
const tokenStoreScript = `umask 077
cat > "$1"
`

// tokenRunScript runs a wrangler step ("$@" after the token file) with the
// API token from the tmpfs in its environment, so the token is never an
// argument.
const tokenRunScript = `CLOUDFLARE_API_TOKEN=$(cat "$1") || exit 1
export CLOUDFLARE_API_TOKEN
shift
exec "$@"
`

// argv is a wrangler step's argv: as it is after a device login, wrapped by
// tokenRunScript with an API token.
func (c *cloudflare) argv(a ...string) []string {
	if c == nil || !c.fromEnv {
		return a
	}
	return append([]string{"sh", "-c", tokenRunScript, "sh", tokenFile}, a...)
}

// signIn signs in to Cloudflare in the container b and picks the account.
// With an API token in the environment it hands the token to the container
// through stdin and uses it, with no device login; otherwise it runs the
// device login and reads its token. The client is returned also when only
// the account pick fails.
func signIn(ctx context.Context, b box, t *op.Terminal, ia op.Interactor) (*cloudflare, error) {
	if token := envToken(); token != "" {
		var stderr bytes.Buffer
		err := b.run(ctx, command{argv: []string{"sh", "-c", tokenStoreScript, "sh", tokenFile}, stdin: strings.NewReader(token), stdout: io.Discard, stderr: &stderr})
		if err != nil {
			return nil, childError(ctx, err, &stderr, op.CodeCloudflareLoginFailed, "store the Cloudflare API token in the container")
		}
		if t == nil && ia != nil {
			ia.Step(op.LoginStep{Provider: providerCloudflare, Kind: op.StepSucceeded, Message: "Cloudflare API token from " + tokenEnv + "; no device approval"})
		}
		cf := &cloudflare{token: token, fromEnv: true}
		return cf, cf.pickAccount(ctx)
	}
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
	sc.stop()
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

const (
	// maxScan bounds the unterminated output the scanner keeps.
	maxScan = 64 << 10
	// codeLabel is the text wrangler prints just before the device code,
	// either on the same line or on its own line after it.
	codeLabel = "enter the code"
	// maxCode bounds a code read after the label; longer text is not taken
	// as a code.
	maxCode = 64
	// fallbackDelay is how long after the URL the scanner waits for a code
	// before it passes wrangler's own text on instead.
	fallbackDelay = 5 * time.Second
	// maxKeptLines and maxKeptBytes bound the text after the URL that the
	// fallback passes on.
	maxKeptLines = 6
	maxKeptBytes = 300
)

// deviceScanner turns wrangler's device login output into an open_url and
// a device_code step. Only complete lines are read, so a URL or code split
// across chunks is seen whole. The code is found by the label wrangler
// prints before it, not by its shape, since Cloudflare decides that shape.
// When no code is recognised shortly after the URL, one device_code step
// carries the few lines wrangler printed after the URL, so the person still
// sees the code. Nothing else from the output is returned or logged.
//
// The fallback timer runs on its own goroutine, so a mutex guards the state
// and every emit; stop ends the scanner so no step follows the login's end.
type deviceScanner struct {
	emit  func(op.LoginStep)
	delay time.Duration // fallbackDelay when zero

	mu       sync.Mutex
	tail     []byte
	sawURL   bool
	sawCode  bool
	labelled bool // the label line was seen; the next non-empty line is the code
	late     bool // the timer fired before any text was kept
	stopped  bool
	kept     []string
	keptLen  int
	timer    *time.Timer
}

func (d *deviceScanner) Write(b []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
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

// stop ends the scanner: the fallback timer is cancelled and no step is
// emitted afterwards.
func (d *deviceScanner) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
	}
}

func (d *deviceScanner) line(raw string) {
	if d.stopped {
		return
	}
	l := printable(ansiPattern.ReplaceAllString(raw, ""))
	urlLine := false
	if !d.sawURL {
		if u := urlPattern.FindString(l); u != "" {
			d.sawURL, urlLine = true, true
			d.emit(op.LoginStep{Provider: providerCloudflare, Kind: op.StepOpenURL, URL: u, Message: "open this URL and approve the Cloudflare sign-in"})
			delay := d.delay
			if delay <= 0 {
				delay = fallbackDelay
			}
			d.timer = time.AfterFunc(delay, d.timeout)
		}
	}
	if d.sawCode {
		return
	}
	if c := d.code(l); c != "" {
		d.sawCode = true
		d.emit(op.LoginStep{Provider: providerCloudflare, Kind: op.StepDeviceCode, Code: c, Message: "enter this code at the URL"})
		return
	}
	if d.sawURL && !urlLine {
		d.keep(l)
		if d.late && len(d.kept) > 0 {
			d.fallback()
		}
	}
}

// code returns the device code the line l holds, or "": a user_code in a
// URL, the text after the label (on its line or the next non-empty one),
// or the older XXXX-XXXX form anywhere.
func (d *deviceScanner) code(l string) string {
	for _, raw := range urlPattern.FindAllString(l, -1) {
		if u, err := url.Parse(raw); err == nil {
			if c := strings.TrimSpace(u.Query().Get("user_code")); c != "" && len(c) <= maxCode {
				return c
			}
		}
	}
	t := strings.TrimSpace(l)
	if d.labelled && t != "" {
		d.labelled = false
		if len(t) <= maxCode {
			return t
		}
	}
	if i := strings.Index(strings.ToLower(l), codeLabel); i >= 0 {
		rest := strings.TrimSpace(l[i+len(codeLabel):])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
		if rest == "" {
			d.labelled = true
		} else if len(rest) <= maxCode {
			return rest
		}
	}
	return devicePattern.FindString(l)
}

// keep adds a non-empty line after the URL to the fallback text, within its
// bounds.
func (d *deviceScanner) keep(l string) {
	t := strings.TrimSpace(l)
	if t == "" || len(d.kept) >= maxKeptLines || d.keptLen >= maxKeptBytes {
		return
	}
	if room := maxKeptBytes - d.keptLen; len(t) > room {
		t = strings.ToValidUTF8(t[:room], "")
	}
	d.kept = append(d.kept, t)
	d.keptLen += len(t)
}

// timeout runs when no code was recognised within the delay after the URL.
func (d *deviceScanner) timeout() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped || d.sawCode {
		return
	}
	if len(d.kept) == 0 {
		d.late = true
		return
	}
	d.fallback()
}

// fallback emits the one device_code step that carries wrangler's own text
// after the URL.
func (d *deviceScanner) fallback() {
	d.sawCode = true
	d.emit(op.LoginStep{Provider: providerCloudflare, Kind: op.StepDeviceCode, Code: strings.Join(d.kept, " "),
		Message: "no Cloudflare code was recognised; this is what wrangler printed after the URL"})
}

// printable drops control characters left after ANSI stripping, so wrangler's
// text cannot drive the terminal it is shown on.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return -1
		}
		return r
	}, s)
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
		argv:   s.cf.argv("wrangler", "secret", "put", name, "--name", s.owner.workerName()),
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
	return deployWorker(ctx, s.box, s.cf, s.owner.workerName(), vars, secrets)
}

// deployWorker deploys the Worker name from the image in the container b
// with the session cf (see deploy). extra are further wrangler deploy
// arguments.
func deployWorker(ctx context.Context, b box, cf *cloudflare, name string, vars map[string]string, secrets map[string]string, extra ...string) error {
	mode := "keep"
	var stdin io.Reader
	if secrets != nil {
		raw, err := json.Marshal(secrets)
		if err != nil {
			return op.Wrap(op.CodeWorkerDeployFailed, err)
		}
		mode, stdin = "secrets", bytes.NewReader(raw)
	}
	argv := cf.argv("sh", "-c", deployScript, "sh", mode, image.WorkerDir, secretsDir,
		"--no-bundle", "--name", name)
	for _, k := range []string{varOwner, varOwnerID, varOwnerType, varClientID, varSlug} {
		if vars[k] != "" {
			argv = append(argv, "--var", k+":"+vars[k])
		}
	}
	argv = append(argv, extra...)
	var stderr bytes.Buffer
	err := b.run(ctx, command{argv: argv, env: cf.env(), stdin: stdin, stdout: io.Discard, stderr: &stderr})
	if err != nil {
		return childError(ctx, err, &stderr, op.CodeWorkerDeployFailed, "wrangler deploy")
	}
	return nil
}
