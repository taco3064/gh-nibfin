package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The user-facing words are station and jobs. These are the words and the
// commands they replaced.
var oldWording = regexp.MustCompile(`(?i:\brunners?\b|\bslots?\b|gh nibfin (runner|host)\b|\bhost (add|remove|code|list|revoke)\b)|Nibfin host\b`)

// allowedWording are the uses that are not Nibfin's own words. Each is taken
// out of a text before it is checked.
var allowedWording = []*regexp.Regexp{
	// GitHub's own runners.
	regexp.MustCompile(`GitHub Actions('s)? (self-hosted )?runners?`),
	regexp.MustCompile(`GitHub-hosted runners?`),
	regexp.MustCompile(`GitHub's runners`),
	regexp.MustCompile(`GitHub's Windows Server 2025 runners?`),
	regexp.MustCompile(`--deny-self-hosted-runners`),
	// Workflow files of earlier releases, which init still removes.
	regexp.MustCompile(`nibfin-shared-runner\.yml|nibfin-runner-request\.yml`),
	// nibfin-core's file name commands/runner.json, quoted as such.
	regexp.MustCompile(`\b(commands/)?runner\.json\b`),
	// Field names of settings.json, status.json, the Worker's /status and the
	// Live data, quoted as such.
	regexp.MustCompile("`(providers\\.<p>\\.)?slots`|`runners(\\.error)?`"),
}

// perUserWording is how the website described an App and a Worker of each
// user's own, and the commands and flags of that time.
var perUserWording = regexp.MustCompile(`(?i:\byour own (Nibfin )?(App|Worker)\b|\byour account's own\b|\byour (own )?Cloudflare account\b|\byour (Nibfin )?Worker\b|gh nibfin runner\b|--count\b|--worker\b)`)

// operatorWording is how the website named the person who runs the shared App,
// Worker and Plus; it now says "Nibfin's operator" and keeps "owner" for the
// repository owner on GitHub.
var operatorWording = regexp.MustCompile(`(?i:Nibfin owner)|the Owner|Owner's|Owner’s`)

// stageCountWording is a count of stages other than five; only Scope, Shape,
// Deliver, Review and Repair are stages, and the site always says five.
var stageCountWording = regexp.MustCompile(`(?i)\b(one|two|three|four|six|seven|eight|nine|[0-46-9]) stages\b`)

// settingsSlots is the field of settings.json as a JSON example on the website
// quotes it.
var settingsSlots = regexp.MustCompile(`"slots":`)

// wireLiterals are whole string literals that are field names or messages
// about a field of data nibfin-host, the Worker or the Live data define.
var wireLiterals = map[string]bool{
	"slots": true, "runners": true, "%s slots: %v": true,
	// What the machine id is hashed with into the name a station registered
	// under, which must not change.
	"gh-nibfin runner\n": true,
}

func checkWording(t *testing.T, where, text string) {
	t.Helper()
	for _, a := range allowedWording {
		text = a.ReplaceAllString(text, "")
	}
	if loc := oldWording.FindStringIndex(text); loc != nil {
		t.Errorf("%s says %q: …%s…", where, text[loc[0]:loc[1]], text[max(0, loc[0]-40):min(len(text), loc[1]+40)])
	}
}

// checkStageCount reports a count of stages other than five.
func checkStageCount(t *testing.T, where, text string) {
	t.Helper()
	if loc := stageCountWording.FindStringIndex(text); loc != nil {
		t.Errorf("%s says %q: …%s…", where, text[loc[0]:loc[1]], text[max(0, loc[0]-40):min(len(text), loc[1]+40)])
	}
}

// checkOperatorWording reports the old names of the service operator. It is not
// part of checkWording: README.md and docs/reference.md are outside it.
func checkOperatorWording(t *testing.T, where, text string) {
	t.Helper()
	if loc := operatorWording.FindStringIndex(text); loc != nil {
		t.Errorf("%s says %q for the service operator: …%s…", where, text[loc[0]:loc[1]], text[max(0, loc[0]-40):min(len(text), loc[1]+40)])
	}
}

func TestNoOldWording(t *testing.T) {
	root := filepath.Join("..", "..")
	t.Run("command tree", func(t *testing.T) {
		var walk func(c *cobra.Command)
		walk = func(c *cobra.Command) {
			for _, s := range []string{c.Name(), c.Use, c.Short, c.Long} {
				checkWording(t, c.CommandPath(), s)
			}
			c.Flags().VisitAll(func(f *pflag.Flag) { checkWording(t, c.CommandPath()+" --"+f.Name, f.Name+" "+f.Usage) })
			for _, a := range commandSchema(c) {
				for _, arg := range a.Args {
					checkWording(t, c.CommandPath()+" argument", arg.Name)
				}
			}
			for _, sub := range c.Commands() {
				walk(sub)
			}
		}
		walk(testRoot())
	})
	t.Run("Go strings", func(t *testing.T) {
		eachFile(t, filepath.Join(root, "internal"), func(path string) {
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			skip := map[ast.Node]bool{}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Field:
					if x.Tag != nil {
						skip[x.Tag] = true
					}
				case *ast.ImportSpec:
					skip[x.Path] = true
				case *ast.BasicLit:
					if x.Kind == token.STRING && !skip[x] {
						if s, err := strconv.Unquote(x.Value); err == nil && !wireLiterals[s] {
							checkWording(t, fset.Position(x.Pos()).String(), s)
						}
					}
				}
				return true
			})
		})
	})
	t.Run("documents", func(t *testing.T) {
		for _, f := range []string{"README.md", "docs/reference.md", "dashboard/src/app/data/commands.json"} {
			b, err := os.ReadFile(filepath.Join(root, f))
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(b), "\n") {
				checkWording(t, f+":"+strconv.Itoa(i+1), line)
				if strings.HasSuffix(f, ".json") {
					checkOperatorWording(t, f+":"+strconv.Itoa(i+1), line)
				}
			}
		}
	})
	t.Run("website", func(t *testing.T) {
		files := []string{
			filepath.Join(root, "dashboard", "astro.config.mjs"),
			// The architecture figure's own text, which the page shows.
			filepath.Join(root, "dashboard", "src", "app", "components", "ArchitectureDiagram.tsx"),
			filepath.Join(root, "dashboard", "src", "app", "lib", "architecture.ts"),
		}
		eachFile(t, filepath.Join(root, "dashboard", "src", "app", "content", "docs"), func(path string) {
			if ext := filepath.Ext(path); ext == ".md" || ext == ".mdx" {
				files = append(files, path)
			}
		})
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(b), "\n") {
				where := filepath.ToSlash(f) + ":" + strconv.Itoa(i+1)
				checkWording(t, where, settingsSlots.ReplaceAllString(line, ""))
				checkOperatorWording(t, where, line)
				checkStageCount(t, where, line)
				if found := perUserWording.FindString(line); found != "" {
					t.Errorf("%s says %q", where, found)
				}
			}
		}
	})
	t.Run("front end", func(t *testing.T) {
		src := filepath.Join(root, "dashboard", "src")
		for _, dir := range []string{"dashboard", "components", "lib", "app", "worker"} {
			eachFile(t, filepath.Join(src, dir), func(path string) {
				slash := filepath.ToSlash(path)
				ext := filepath.Ext(path)
				// The website's pages and the command reference data are read
				// above.
				if ext != ".ts" && ext != ".tsx" && ext != ".astro" || strings.Contains(slash, "/src/app/content/") || strings.Contains(slash, ".test.") || strings.HasSuffix(slash, "/worker/testing.ts") {
					return
				}
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range visibleText(string(b), ext != ".ts") {
					if !wireLiterals[s] && !strings.Contains(s, "data-slot") && !strings.Contains(s, "[slot=") {
						checkWording(t, slash, s)
						checkOperatorWording(t, slash, s)
						checkStageCount(t, slash, s)
					}
				}
			})
		}
	})
}

func eachFile(t *testing.T, dir string, fn func(path string)) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			fn(path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// notText matches what precedes a string literal that no one reads: a module
// path, or the value of a data or class attribute.
var notText = regexp.MustCompile(`(\bfrom|\bimport|\bimport\(|\b(data-[\w-]+|className)=)\s*\{?$`)

// visibleText returns the string literals, template text and JSX text of a
// TypeScript source, leaving out comments, identifiers, object keys, module
// paths and data attributes.
func visibleText(src string, jsx bool) []string {
	l := &tsLexer{src: src, jsx: jsx}
	l.code(0)
	return l.out
}

type tsLexer struct {
	src string
	pos int
	jsx bool
	out []string
}

func (l *tsLexer) rest(prefix string) bool { return strings.HasPrefix(l.src[l.pos:], prefix) }

// before is the source up to the position, without trailing space.
func (l *tsLexer) before() string {
	return strings.TrimRight(l.src[max(0, l.pos-60):l.pos], " \t\r\n")
}

// startsExpression reports whether an expression may start here, so that < is
// a JSX element and / a regular expression.
func (l *tsLexer) startsExpression() bool {
	b := l.before()
	if b == "" || strings.HasSuffix(b, "return") {
		return true
	}
	return strings.ContainsRune("(=,:?&|{}[;!>", rune(b[len(b)-1]))
}

// code lexes code until the unmatched closing brace end, or the end of the
// source when end is 0.
func (l *tsLexer) code(end byte) {
	depth := 0
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case l.rest("//"):
			l.skipTo("\n")
		case l.rest("/*"):
			l.skipTo("*/")
		case l.rest("<!--"):
			l.skipTo("-->")
		case c == '\'' || c == '"':
			l.quoted(c)
		case c == '`':
			l.template()
		case c == '/' && l.startsExpression() && !l.rest("/>"):
			l.regexpLiteral()
		case l.jsx && c == '<' && l.pos+1 < len(l.src) && (isLetter(l.src[l.pos+1]) || l.src[l.pos+1] == '>') && l.startsExpression():
			l.element()
		case c == '{':
			depth++
			l.pos++
		case c == end && depth == 0:
			l.pos++
			return
		case c == '}':
			depth--
			l.pos++
		default:
			l.pos++
		}
	}
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func (l *tsLexer) skipTo(end string) {
	if i := strings.Index(l.src[l.pos:], end); i >= 0 {
		l.pos += i + len(end)
		return
	}
	l.pos = len(l.src)
}

func (l *tsLexer) quoted(q byte) {
	skip := notText.MatchString(l.before())
	start := l.pos + 1
	for l.pos++; l.pos < len(l.src) && l.src[l.pos] != q && l.src[l.pos] != '\n'; l.pos++ {
		if l.src[l.pos] == '\\' {
			l.pos++
		}
	}
	s := l.src[start:min(l.pos, len(l.src))]
	l.pos++
	// A quoted object key is followed by a colon.
	after := strings.TrimLeft(l.src[min(l.pos, len(l.src)):], " \t")
	before := strings.TrimRight(l.src[:start-1], " \t\r\n")
	key := strings.HasPrefix(after, ":") && (strings.HasSuffix(before, "{") || strings.HasSuffix(before, ","))
	if !skip && !key {
		l.out = append(l.out, s)
	}
}

func (l *tsLexer) template() {
	l.pos++
	start := l.pos
	flush := func() { l.out = append(l.out, l.src[start:min(l.pos, len(l.src))]) }
	for l.pos < len(l.src) {
		switch {
		case l.src[l.pos] == '\\':
			l.pos += 2
		case l.src[l.pos] == '`':
			flush()
			l.pos++
			return
		case l.rest("${"):
			flush()
			l.pos += 2
			l.code('}')
			start = l.pos
		default:
			l.pos++
		}
	}
}

func (l *tsLexer) regexpLiteral() {
	class := false
	for l.pos++; l.pos < len(l.src) && l.src[l.pos] != '\n'; l.pos++ {
		switch c := l.src[l.pos]; {
		case c == '\\':
			l.pos++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			l.pos++
			return
		}
	}
}

// element lexes one JSX element with its attributes and children.
func (l *tsLexer) element() {
	// The tag and its attributes.
	for l.pos++; l.pos < len(l.src); {
		switch c := l.src[l.pos]; {
		case c == '"' || c == '\'':
			l.quoted(c)
		case c == '{':
			l.pos++
			l.code('}')
		case l.rest("/*"):
			l.skipTo("*/")
		case l.rest("/>"):
			l.pos += 2
			return
		case c == '>':
			l.pos++
			l.children()
			return
		default:
			l.pos++
		}
	}
}

func (l *tsLexer) children() {
	start := l.pos
	flush := func() {
		if s := strings.TrimSpace(l.src[start:l.pos]); s != "" {
			l.out = append(l.out, strings.Join(strings.Fields(s), " "))
		}
	}
	for l.pos < len(l.src) {
		switch {
		case l.rest("</"):
			flush()
			l.skipTo(">")
			return
		case l.src[l.pos] == '<':
			flush()
			l.element()
			start = l.pos
		case l.src[l.pos] == '{':
			flush()
			l.pos++
			l.code('}')
			start = l.pos
		default:
			l.pos++
		}
	}
}

func TestVisibleText(t *testing.T) {
	src := "import x from './runner'\n// a runner\nconst a = { 'slot': runners.slots, b: /slot'/ }\n" +
		"const c = <p data-slot=\"slot\" className=\"slot\">Add Runners <b title=\"slot title\">{`${n} slots`}</b> here</p>\nconst d = f<T>('plain')\n"
	got := strings.Join(visibleText(src, true), "|")
	if want := "Add Runners|slot title|| slots|here|plain"; got != want {
		t.Errorf("visible text = %q, want %q", got, want)
	}
}
