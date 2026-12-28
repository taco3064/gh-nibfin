package op

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// wantInvalidArgument fails the fuzz case unless err is an *Error with the
// invalid-argument code, the only error these parsers define.
func wantInvalidArgument(t *testing.T, err error) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeInvalidArgument {
		t.Fatalf("error %v is not an invalid-argument *Error", err)
	}
}

func FuzzParseIssueRefs(f *testing.F) {
	hosts := []string{"github.com", "ghe.example.com"}
	old := knownHosts
	knownHosts = func() []string { return hosts }
	f.Cleanup(func() { knownHosts = old })

	for _, s := range []struct{ repo, refs string }{
		{"github.com/o/r", "12"},
		{"github.com/o/r", "#13"},
		{"github.com/o/r", "12\n#12\n13"},
		{"", "https://github.com/o/r/issues/7/"},
		{"", "https://GitHub.com/o/r/issues/7?x=1#c"},
		{"", "https://ghe.example.com/o/r/issues/7"},
		{"github.com/o/r", "0"},
		{"github.com/o/r", "2147483648"},
		{"", "https://github.com/o/r/pull/7"},
		{"", "https://github.com:443/o/r/issues/7"},
		{"", "https://user@github.com/o/r/issues/7"},
		{"github.com/o", "5"},
		{"", "https://other.example.org/o/r/issues/7"},
		{"", "https://github.com/o/r/issues/7\nhttps://ghe.example.com/o/r/issues/7"},
		{"", ""},
		{"", "abc"},
		{"", "https://github.com/%zz/r/issues/7"},
		{"github.com/o/r", strings.Repeat("9", 400)},
	} {
		f.Add(s.repo, s.refs)
	}
	f.Fuzz(func(t *testing.T, repo, refs string) {
		var in []string
		if refs != "" {
			in = strings.Split(refs, "\n")
		}
		out, err := parseIssueRefs(repo, in)
		if err != nil {
			wantInvalidArgument(t, err)
			return
		}
		if len(out) == 0 {
			t.Fatal("no refs and no error")
		}
		for _, r := range out {
			if r.Number < 1 || r.Number > math.MaxInt32 || r.Owner == "" || r.Name == "" {
				t.Fatalf("bad ref %+v", r)
			}
			if r.Host != out[0].Host {
				t.Fatalf("refs on two hosts: %+v", out)
			}
		}
		known := false
		for _, h := range hosts {
			known = known || h == out[0].Host
		}
		if !known {
			t.Fatalf("host %q is not a known host", out[0].Host)
		}
	})
}

func FuzzParseCode(f *testing.F) {
	for _, s := range []string{
		"123.abc_-X", "0.x", "012.x", "123.", ".x", "123.a.b", "123.42.x", "123.0.x", "1.2.3.x",
		"1." + strings.Repeat("a", 257), "", "-1.x", "１２.ü",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := parseCode(s)
		if err != nil {
			wantInvalidArgument(t, err)
			return
		}
		if c.installation <= 0 || c.user < 0 || !codePattern.MatchString(c.code) {
			t.Fatalf("accepted %q as %+v", s, c)
		}
	})
}

func FuzzParseMemory(f *testing.F) {
	for _, s := range []string{
		"auto", "12G", "2g", "2147483648", "1G", "0", "Auto",
		"9223372036854775807T", "12GB", "", "-2G", " 12G",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := parseMemory(s)
		if err != nil {
			wantInvalidArgument(t, err)
			return
		}
		if s == "auto" {
			if c != (budgetChoice{}) {
				t.Fatalf("auto gave %+v", c)
			}
			return
		}
		if c.bytes < jobMemory {
			t.Fatalf("%q gave %d bytes, below one job", s, c.bytes)
		}
	})
}
