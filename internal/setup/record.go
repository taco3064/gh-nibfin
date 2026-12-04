package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// The Worker record (Proposal R5.89): setup writes where the owner's Worker
// is, and which App it serves, into one secret gist of the caller, so other
// commands find the Worker with the gh login alone instead of a Cloudflare
// sign-in. The record holds only public identifiers; the App's private key,
// the webhook secret, host keys and tokens never go into it (R1.17).

// recordDescription names the caller's record gist. Lookup goes by this
// description and the owner's file name, so nothing else is stored. A test
// profile has its own gist, so writing one set's record never patches the
// other's gist.
func recordDescription() string {
	if p := profile.Name(); p != "" {
		return "Nibfin Worker record " + p + " (gh nibfin setup; no secrets)"
	}
	return "Nibfin Worker record (gh nibfin setup; no secrets)"
}

// recordVersion is the record format this code writes and reads.
const recordVersion = 1

// gistPage is the largest page GET /gists allows.
const gistPage = 100

// maxGistPages bounds the listing, so a server that always answers a full
// page cannot keep the lookup going for ever.
const maxGistPages = 1000

// recordFile is the owner's file in the record gist. One file per owner
// lets an update for one owner leave the other owners' files untouched,
// since a gist PATCH keeps the files it does not name.
func recordFile(ownerID int64) string {
	return "nibfin-worker-" + strconv.FormatInt(ownerID, 10) + profile.Suffix() + ".json"
}

// record is the content of one owner's file.
type record struct {
	Version   int         `json:"version"`
	Owner     recordOwner `json:"owner"`
	WorkerURL string      `json:"workerUrl"`
	App       recordApp   `json:"app"`
}

type recordOwner struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
	Type  string `json:"type"`
}

// recordApp is the App the Worker serves. Slug and id are written only when
// they were verified against GitHub or the Worker.
type recordApp struct {
	Slug     string `json:"slug,omitempty"`
	ID       int64  `json:"id,omitempty"`
	ClientID string `json:"clientId"`
}

// clientIDPattern is a GitHub App client id.
var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// workerURLOK reports whether raw is the owner's Worker URL; tests replace
// it to accept their local Worker.
var workerURLOK = isWorkerURL

// isWorkerURL accepts only https://nibfin-<owner id>.<subdomain>.workers.dev,
// with exactly the selected profile's suffix after the id when there is one,
// and with no port, path, query or userinfo, because the gh token is sent to
// it.
func isWorkerURL(raw string, o owner) bool {
	rest, ok := strings.CutPrefix(raw, "https://"+o.workerName()+".")
	if !ok {
		return false
	}
	sub, ok := strings.CutSuffix(rest, ".workers.dev")
	return ok && subdomainPattern.MatchString(sub)
}

// newRecord is the record setup writes for o.
func newRecord(o owner, workerURL string, app recordApp) record {
	return record{Version: recordVersion, Owner: recordOwner{Login: o.Login, ID: o.ID, Type: o.Type}, WorkerURL: workerURL, App: app}
}

func (r record) encode() string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b) + "\n"
}

// check validates a record read for o.
func (r record) check(o owner) error {
	switch {
	case r.Version != recordVersion:
		return fmt.Errorf("version %d", r.Version)
	case r.Owner.ID != o.ID || r.Owner.Type != o.Type:
		return fmt.Errorf("it names the %s %d", r.Owner.Type, r.Owner.ID)
	case !loginPattern.MatchString(r.Owner.Login):
		return fmt.Errorf("the login %q", r.Owner.Login)
	case !workerURLOK(r.WorkerURL, o):
		return fmt.Errorf("the Worker URL %q is not %s on workers.dev", r.WorkerURL, o.workerName())
	case !clientIDPattern.MatchString(r.App.ClientID):
		return fmt.Errorf("the App client id %q", r.App.ClientID)
	case r.App.Slug != "" && !slugPattern.MatchString(r.App.Slug):
		return fmt.Errorf("the App slug %q", r.App.Slug)
	case r.App.ID < 0:
		return fmt.Errorf("the App id %d", r.App.ID)
	}
	return nil
}

// recordGist is the caller's record gist as the listing shows it.
type recordGist struct {
	ID  string
	URL string
	// others are further gists with the record description, which are
	// ignored.
	others []string
}

// gistItem is one gist of GET /gists. Only the id, the description, the
// owner, the visibility and the creation time are used; file content is
// read through GET /gists/{id}.
type gistItem struct {
	ID          string    `json:"id"`
	HTMLURL     string    `json:"html_url"`
	Description string    `json:"description"`
	Public      bool      `json:"public"`
	CreatedAt   time.Time `json:"created_at"`
	Owner       *struct {
		ID int64 `json:"id"`
	} `json:"owner"`
}

// gistIDPattern is a gist id.
var gistIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// gistScope reads the gh login with its scopes. When GitHub reports the
// scopes (an OAuth token) and gist is not among them, the record can be
// neither read nor written: scope_missing. A token whose scopes GitHub does
// not report continues. It returns the caller's user id.
func gistScope(ctx context.Context, gh restClient) (int64, error) {
	resp, err := gh.RequestWithContext(ctx, http.MethodGet, "user", nil)
	if err != nil {
		return 0, ghFailed(ctx, err, "read the gh login")
	}
	defer resp.Body.Close()
	var u ghAccount
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u); err != nil || u.ID <= 0 {
		return 0, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned no account for the gh login")
	}
	vals, ok := resp.Header[http.CanonicalHeaderKey("X-OAuth-Scopes")]
	if !ok {
		return u.ID, nil
	}
	for _, v := range vals {
		for _, s := range strings.Split(v, ",") {
			if strings.TrimSpace(s) == "gist" {
				return u.ID, nil
			}
		}
	}
	return 0, scopeMissing()
}

func scopeMissing() error {
	return op.Errorf(op.CodeScopeMissing, "the gh login cannot read or write your gists, where the Nibfin Worker record lives; run gh auth refresh -s gist and try again")
}

// findRecordGist lists the caller's gists page by page and returns the
// oldest secret gist of the caller with the record description, or nil.
func findRecordGist(ctx context.Context, gh restClient, callerID int64) (*recordGist, error) {
	var found []gistItem
	description := recordDescription()
	for page := 1; ; page++ {
		if page > maxGistPages {
			return nil, op.Errorf(op.CodeGitHubAPIFailed, "GitHub listed more than %d gists", maxGistPages*gistPage)
		}
		var items []gistItem
		err := gh.DoWithContext(ctx, http.MethodGet, "gists?per_page="+strconv.Itoa(gistPage)+"&page="+strconv.Itoa(page), nil, &items)
		if err != nil {
			if httpStatus(err) == http.StatusForbidden {
				return nil, scopeMissing()
			}
			return nil, ghFailed(ctx, err, "list your gists")
		}
		for _, g := range items {
			if g.Description == description && !g.Public && g.Owner != nil && g.Owner.ID == callerID && gistIDPattern.MatchString(g.ID) {
				found = append(found, g)
			}
		}
		if len(items) < gistPage {
			break
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(found, func(a, b gistItem) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	g := &recordGist{ID: found[0].ID, URL: found[0].HTMLURL}
	for _, x := range found[1:] {
		g.others = append(g.others, x.HTMLURL)
	}
	return g, nil
}

// name is how messages refer to the gist.
func (g *recordGist) name() string {
	if g.URL != "" {
		return g.URL
	}
	return "gist " + g.ID
}

// invalidRecord is a record file that exists but cannot be used.
type invalidRecord struct {
	gist string
	file string
	why  string
}

func (e *invalidRecord) Error() string {
	return fmt.Sprintf("the Nibfin Worker record %s in %s is not usable (%s)", e.file, e.gist, e.why)
}

// gistFile is one file of GET /gists/{id}.
type gistFile struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}

// readGistFiles reads the files of the gist g. found is false when the
// gist is gone.
func readGistFiles(ctx context.Context, gh restClient, g *recordGist) (files map[string]*gistFile, found bool, err error) {
	var full struct {
		Files map[string]*gistFile `json:"files"`
	}
	if err := gh.DoWithContext(ctx, http.MethodGet, "gists/"+g.ID, nil, &full); err != nil {
		switch httpStatus(err) {
		case http.StatusNotFound:
			return nil, false, nil
		case http.StatusForbidden:
			return nil, false, scopeMissing()
		}
		return nil, false, ghFailed(ctx, err, "read the gist "+g.name())
	}
	return full.Files, true, nil
}

// decodeRecord reads the file name of the gist g as o's record; a file
// that cannot be used is an *invalidRecord.
func decodeRecord(g *recordGist, name string, f *gistFile, o owner) (*record, error) {
	bad := func(why string) error { return &invalidRecord{gist: g.name(), file: name, why: why} }
	if f.Truncated {
		return nil, bad("truncated")
	}
	dec := json.NewDecoder(strings.NewReader(f.Content))
	dec.DisallowUnknownFields()
	var r record
	if err := dec.Decode(&r); err != nil {
		return nil, bad(err.Error())
	}
	if dec.More() {
		return nil, bad("trailing data")
	}
	if err := r.check(o); err != nil {
		return nil, bad(err.Error())
	}
	return &r, nil
}

// readRecord reads o's file from the gist g. It returns nil when the file
// or the gist is absent, and an *invalidRecord when the file cannot be
// used.
func readRecord(ctx context.Context, gh restClient, g *recordGist, o owner) (*record, error) {
	files, found, err := readGistFiles(ctx, gh, g)
	if err != nil || !found {
		return nil, err
	}
	name := recordFile(o.ID)
	f := files[name]
	if f == nil {
		return nil, nil
	}
	return decodeRecord(g, name, f, o)
}

// recordFilePattern is an owner's file name of the selected set; its number
// is the owner id. A file of another set does not match.
func recordFilePattern() *regexp.Regexp {
	return regexp.MustCompile(`^nibfin-worker-([1-9][0-9]{0,18})` + regexp.QuoteMeta(profile.Suffix()) + `\.json$`)
}

// readRecords reads every owner's file of the gist g, in file name order:
// the usable records, and the files that cannot be used. The owner id comes
// from the file name, the login and the type from the record, which must
// name the same owner.
func readRecords(ctx context.Context, gh restClient, g *recordGist) ([]record, []*invalidRecord, error) {
	files, found, err := readGistFiles(ctx, gh, g)
	if err != nil || !found {
		return nil, nil, err
	}
	names := make([]string, 0, len(files))
	pattern := recordFilePattern()
	for n := range files {
		if pattern.MatchString(n) && files[n] != nil {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	var good []record
	var bad []*invalidRecord
	for _, n := range names {
		id, _ := strconv.ParseInt(pattern.FindStringSubmatch(n)[1], 10, 64)
		var head struct {
			Owner recordOwner `json:"owner"`
		}
		_ = json.Unmarshal([]byte(files[n].Content), &head)
		o := owner{Login: head.Owner.Login, ID: id, Type: head.Owner.Type}
		if o.Type != typeUser && o.Type != typeOrg {
			bad = append(bad, &invalidRecord{gist: g.name(), file: n, why: fmt.Sprintf("the owner type %q", o.Type)})
			continue
		}
		r, err := decodeRecord(g, n, files[n], o)
		var inv *invalidRecord
		if errors.As(err, &inv) {
			bad = append(bad, inv)
			continue
		}
		good = append(good, *r)
	}
	return good, bad, nil
}

// gistFiles is the files part of a gist write.
func gistFiles(o owner, r record) map[string]any {
	return map[string]any{recordFile(o.ID): map[string]string{"content": r.encode()}}
}

// writeRecord writes r as o's file: into g when there is one, else into a
// new secret gist. The new gist is posted once, since a retried POST could
// create a second gist; a later run finds the one GitHub created.
func writeRecord(ctx context.Context, gh restClient, g *recordGist, o owner, r record) (*recordGist, error) {
	method, path := http.MethodPatch, "gists/"
	body := map[string]any{"files": gistFiles(o, r)}
	if g == nil {
		method, path = http.MethodPost, "gists"
		body["description"], body["public"] = recordDescription(), false
		ctx = ghretry.Once(ctx)
	} else {
		path += g.ID
	}
	b, _ := json.Marshal(body)
	var out gistItem
	if err := gh.DoWithContext(ctx, method, path, bytes.NewReader(b), &out); err != nil {
		switch httpStatus(err) {
		case http.StatusForbidden, http.StatusNotFound:
			return nil, scopeMissing()
		}
		return nil, ghFailed(ctx, err, "write the Nibfin Worker record to your gist")
	}
	if g != nil {
		return g, nil
	}
	if !gistIDPattern.MatchString(out.ID) {
		return nil, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the gist id %q", out.ID)
	}
	return &recordGist{ID: out.ID, URL: out.HTMLURL}, nil
}
