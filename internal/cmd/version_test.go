package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVersionDevelopmentBuild(t *testing.T) {
	code, out, errOut := execute(t, "--version")
	if code != 0 || errOut != "" {
		t.Fatalf("--version = %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "development build") || !strings.Contains(out, "main") {
		t.Errorf("--version = %q", out)
	}
}

// TestVersionReleaseBuild builds the module with the two -X flags the release
// script sets and runs --version, which proves the flag paths match the
// variables; with a broken profile it also shows --version reads nothing.
func TestVersionReleaseBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the module")
	}
	bin := filepath.Join(t.TempDir(), "gh-nibfin")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	digest := "sha256:" + strings.Repeat("ab", 32)
	const m = "github.com/taco3064/gh-nibfin"
	build := exec.Command("go", "build", "-o", bin,
		"-ldflags", "-X "+m+"/internal/cmd.version=v1.2.3 -X "+m+"/internal/image.pinnedDigest="+digest, m)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	run := exec.Command(bin, "--version")
	run.Env = append(os.Environ(), "GH_TOKEN=", "GITHUB_TOKEN=")
	out, err := run.Output()
	if err != nil {
		t.Fatalf("--version: %v", err)
	}
	want := "gh nibfin v1.2.3 (image ghcr.io/taco3064/nibfin@" + digest + ")\n"
	if string(out) != want {
		t.Errorf("--version = %q, want %q", out, want)
	}
}
