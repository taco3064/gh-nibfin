package profile

import (
	"strings"
	"testing"
)

func TestUnsetAndEmptyAreNoProfile(t *testing.T) {
	t.Setenv(Env, "")
	if Name() != "" || Suffix() != "" || Check() != nil {
		t.Errorf("empty: %q %q %v", Name(), Suffix(), Check())
	}
}

func TestProfileNames(t *testing.T) {
	for _, v := range []string{"e2e", "a", "1234567", "abc123z"} {
		t.Setenv(Env, v)
		if err := Check(); err != nil || Name() != v || Suffix() != "-"+v {
			t.Errorf("%q: %q %q %v", v, Name(), Suffix(), err)
		}
	}
	for _, v := range []string{"E2E", "a-b", "../x", "a b", " e2e", "e2e ", "12345678", "e_2", "é", "a\n", "."} {
		t.Setenv(Env, v)
		err := Check()
		if err == nil || !strings.Contains(err.Error(), "1 to 7 characters of a-z and 0-9") {
			t.Errorf("%q accepted: %v", v, err)
		}
		// A caller that skipped Check still never gets the other set.
		if Name() == "" || Suffix() == "" {
			t.Errorf("%q fell back to no profile", v)
		}
	}
}
