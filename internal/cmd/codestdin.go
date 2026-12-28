package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cli/go-gh/v2/pkg/term"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// --code - reads the registration code from standard input, so that it shows
// in no process list.

// isTerminal reports whether r is a terminal; tests replace it.
var isTerminal = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(f)
}

// stdinCode reads the code, one line. It also returns the reader it read
// through, which holds what follows that line, such as a pasted login code.
func stdinCode(stdin io.Reader, stderr io.Writer, noPrompt bool) (string, *bufio.Reader, error) {
	if isTerminal(stdin) {
		if noPrompt {
			return "", nil, op.Errorf(op.CodeInvalidArgument, "--code - does not ask for the code with --no-prompt; give it on standard input")
		}
		fmt.Fprint(stderr, "registration code: ")
	}
	in := bufio.NewReader(stdin)
	line, err := in.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", nil, op.Errorf(op.CodeInvalidArgument, "--code - cannot read standard input: %v", err)
	}
	code := strings.TrimSpace(line)
	if code == "" {
		return "", nil, op.Errorf(op.CodeInvalidArgument, "--code - found no code on standard input; give it as one line")
	}
	return code, in, nil
}
