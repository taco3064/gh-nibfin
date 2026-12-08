package templates

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
	"go.yaml.in/yaml/v3"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// RESTClient is the part of go-gh's api.RESTClient this package uses. The client
// carries the current gh login; the token never leaves it.
type RESTClient interface {
	DoWithContext(ctx context.Context, method string, path string, body io.Reader, response any) error
}

const perPage = 100

type workflowList struct {
	TotalCount int        `json:"total_count"`
	Workflows  []workflow `json:"workflows"`
}

type workflow struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	State string `json:"state"`
}

type fileContent struct {
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

// listWorkflows lists repo's active workflows under .github/workflows/ other
// than Nibfin's own nibfin-* files, in GitHub's order.
func listWorkflows(ctx context.Context, client RESTClient, base, repo string) ([]workflow, error) {
	var out []workflow
	seen := 0
	for page := 1; ; page++ {
		var list workflowList
		p := fmt.Sprintf("%s/actions/workflows?per_page=%d&page=%d", base, perPage, page)
		if err := client.DoWithContext(ctx, http.MethodGet, p, nil, &list); err != nil {
			return nil, op.Wrap(op.CodeWorkflowsUnreadable, fmt.Errorf("list the workflows of %s: %w", repo, err))
		}
		for _, w := range list.Workflows {
			if w.State == "active" && candidate(w.Path) {
				out = append(out, w)
			}
		}
		seen += len(list.Workflows)
		if len(list.Workflows) < perPage || seen >= list.TotalCount {
			return out, nil
		}
	}
}

// candidate reports whether a workflow path is a readable workflow file that
// is not one of Nibfin's own. Dynamic workflows have no file under
// .github/workflows/.
func candidate(p string) bool {
	dir, name := path.Split(p)
	return dir == Dir+"/" && name != "" && !strings.HasPrefix(name, "nibfin-")
}

// ErrContent is the error of ReadFile when GitHub answered with file content
// it cannot decode.
var ErrContent = errors.New("unreadable file content")

// ReadFile reads the file at path p of repo through the contents API. ref
// names a branch, tag or commit; empty means the default branch. A missing
// file gives found=false and no error. repo is HOST/OWNER/REPO; client must
// be a client for HOST.
func ReadFile(ctx context.Context, client RESTClient, repo, p, ref string) (data []byte, found bool, err error) {
	base, err := repoBase(repo)
	if err != nil {
		return nil, false, err
	}
	return readFile(ctx, client, base, p, ref)
}

func readFile(ctx context.Context, client RESTClient, base, p, ref string) ([]byte, bool, error) {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	u := base + "/contents/" + strings.Join(segs, "/")
	if ref != "" {
		u += "?ref=" + url.QueryEscape(ref)
	}
	var c fileContent
	if err := client.DoWithContext(ctx, http.MethodGet, u, nil, &c); err != nil {
		var h *api.HTTPError
		if errors.As(err, &h) && h.StatusCode == http.StatusNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}
	if c.Encoding != "base64" {
		return nil, false, fmt.Errorf("%w: unexpected content encoding %q", ErrContent, c.Encoding)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\n", "", "\r", "").Replace(c.Content))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", ErrContent, err)
	}
	return raw, true, nil
}

// repoBase turns HOST/OWNER/REPO into the REST path repos/OWNER/REPO.
func repoBase(repo string) (string, error) {
	parts := strings.Split(repo, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", op.Errorf(op.CodeInvalidRepo, "repository %q is not HOST/OWNER/REPO", repo)
	}
	return "repos/" + url.PathEscape(parts[1]) + "/" + url.PathEscape(parts[2]), nil
}

// triggers returns the event names of a workflow's on:, which may be a
// string, a list or a map.
func triggers(raw []byte) ([]string, error) {
	var doc struct {
		On yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse the workflow: %w", err)
	}
	n := &doc.On
	switch n.Kind {
	case 0:
		return nil, nil
	case yaml.ScalarNode:
		return []string{n.Value}, nil
	case yaml.SequenceNode:
		var out []string
		for _, item := range n.Content {
			if item.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("on: has a non-string list item at line %d", item.Line)
			}
			out = append(out, item.Value)
		}
		return out, nil
	case yaml.MappingNode:
		var out []string
		for i := 0; i < len(n.Content); i += 2 {
			out = append(out, n.Content[i].Value)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("on: at line %d is not a string, list or map", n.Line)
	}
}
