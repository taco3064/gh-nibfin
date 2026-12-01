package setup

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// wrangler4Login is wrangler 4.169.1's device login output without a TTY,
// with the code masked: the code sits on its own line after the label, mixed
// case and without a dash.
const wrangler4Login = "\x1b[2m⛅️ wrangler 4.169.1\x1b[0m\n" +
	"─────────────────────────────────────────────\n" +
	"To authorize Wrangler, please visit:\n" +
	"\n" +
	"  https://dash.cloudflare.com/oauth2/device/verify\n" +
	"\n" +
	"and enter the code:\n" +
	"\n" +
	"  a9aaAaAa\n" +
	"\n" +
	"You have 5 minutes to approve this request.\n"

// stepLog collects steps from the scanner and its timer goroutine.
type stepLog struct {
	mu    sync.Mutex
	steps []op.LoginStep
}

func (s *stepLog) add(st op.LoginStep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps = append(s.steps, st)
}

func (s *stepLog) get() []op.LoginStep {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.steps)
}

func scan(t *testing.T, d *deviceScanner, chunks ...string) {
	t.Helper()
	for _, c := range chunks {
		if n, err := d.Write([]byte(c)); n != len(c) || err != nil {
			t.Fatal(n, err)
		}
	}
}

func TestDeviceScannerWrangler4(t *testing.T) {
	split := []string{}
	for i := 0; i < len(wrangler4Login); i += 7 {
		split = append(split, wrangler4Login[i:min(i+7, len(wrangler4Login))])
	}
	for name, chunks := range map[string][]string{"whole": {wrangler4Login}, "split": split} {
		var log stepLog
		d := &deviceScanner{emit: log.add, delay: time.Hour}
		scan(t, d, chunks...)
		d.stop()
		got := log.get()
		if len(got) != 2 || got[0].Kind != op.StepOpenURL || got[0].URL != "https://dash.cloudflare.com/oauth2/device/verify" ||
			got[1].Kind != op.StepDeviceCode || got[1].Code != "a9aaAaAa" || got[1].Provider != providerCloudflare {
			t.Errorf("%s: steps = %+v", name, got)
		}
		for _, s := range got {
			for _, f := range []string{"authorize", "minutes", "wrangler"} {
				if strings.Contains(s.URL+s.Code+s.Message, f) {
					t.Errorf("%s: step %+v carries wrangler text %q", name, s, f)
				}
			}
		}
	}
}

func TestDeviceScannerCodeForms(t *testing.T) {
	for name, tc := range map[string]struct{ out, code string }{
		"same line label": {"visit https://dash.cloudflare.com/x\nand enter the code: Xy12Zq7P\n", "Xy12Zq7P"},
		"url user_code":   {"Opening a link in your default browser: https://dash.cloudflare.com/oauth2/device/verify?user_code=b8bbBbBb\n", "b8bbBbBb"},
		"old dashed":      {"Open https://dash.cloudflare.com/device\nand enter ABCD-EFGH\n", "ABCD-EFGH"},
	} {
		var log stepLog
		d := &deviceScanner{emit: log.add, delay: time.Hour}
		scan(t, d, tc.out)
		d.stop()
		got := log.get()
		if len(got) != 2 || got[1].Kind != op.StepDeviceCode || got[1].Code != tc.code {
			t.Errorf("%s: steps = %+v", name, got)
		}
	}
}

// waitSteps waits until log holds n steps or the deadline passes.
func waitSteps(log *stepLog, n int) []op.LoginStep {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := log.get(); len(got) >= n {
			return got
		}
		time.Sleep(time.Millisecond)
	}
	return log.get()
}

func TestDeviceScannerFallback(t *testing.T) {
	var log stepLog
	d := &deviceScanner{emit: log.add, delay: 10 * time.Millisecond}
	scan(t, d, "Go to https://dash.cloudflare.com/verify\n\nYour pass phrase is\n\x1b[1m  q-r-s\x1b[0m\x07\n")
	got := waitSteps(&log, 2)
	if len(got) != 2 || got[1].Kind != op.StepDeviceCode || got[1].Code != "Your pass phrase is q-r-s" || !strings.Contains(got[1].Message, "no Cloudflare code was recognised") {
		t.Fatalf("steps = %+v", got)
	}
	scan(t, d, "and enter the code: ZZZZ-9999\n")
	d.stop()
	if got := log.get(); len(got) != 2 {
		t.Errorf("a second code followed the fallback: %+v", got)
	}

	// The timer fires before anything after the URL: the next line goes out.
	log = stepLog{}
	d = &deviceScanner{emit: log.add, delay: time.Millisecond}
	scan(t, d, "https://dash.cloudflare.com/verify\n")
	time.Sleep(20 * time.Millisecond)
	if got := log.get(); len(got) != 1 {
		t.Fatalf("steps before any text = %+v", got)
	}
	scan(t, d, "code is "+strings.Repeat("x", 400)+"\nmore\n")
	d.stop()
	got = log.get()
	if len(got) != 2 || len(got[1].Code) != maxKeptBytes {
		t.Errorf("late fallback = %+v", got)
	}
}

func TestDeviceScannerStop(t *testing.T) {
	var log stepLog
	d := &deviceScanner{emit: log.add, delay: 10 * time.Millisecond}
	scan(t, d, "https://dash.cloudflare.com/verify\nsomething else\n")
	d.stop()
	time.Sleep(40 * time.Millisecond)
	scan(t, d, "and enter the code: a9aaAaAa\n")
	if got := log.get(); len(got) != 1 || got[0].Kind != op.StepOpenURL {
		t.Errorf("steps after stop = %+v", got)
	}
}
