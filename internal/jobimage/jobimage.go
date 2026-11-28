// Package jobimage resolves the Nibfin image a repository's Jobs run, so the
// login containers on the runner host run the same image by digest. It lives
// outside internal/op because image and templates import op for their error
// codes; internal/cmd hands Resolve to op.
package jobimage

import (
	"context"
	"fmt"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

// Tests replace these.
var (
	// newREST returns a client for host that carries the current gh login;
	// only go-gh handles its token.
	newREST = func(host string) (templates.RESTClient, error) {
		return api.NewRESTClient(api.ClientOptions{Host: host, Transport: ghretry.Transport(nil)})
	}
	latest = image.Latest
)

// Resolve returns ghcr.io/taco3064/nibfin@sha256:<digest> for repo
// (HOST/OWNER/REPO): the single IMAGE_REF of nibfin-job.yml on its default
// branch, which is the image its Jobs run. When the repository has no
// nibfin-job.yml yet, it is the digest init would pin, the latest attested
// main image. It never returns a tag: a pin that is missing, repeated or not
// a digest is image_unresolved, a failed read repo_unreadable.
func Resolve(ctx context.Context, repo string) (string, error) {
	host, _, ok := strings.Cut(repo, "/")
	if !ok || host == "" {
		return "", op.Errorf(op.CodeInvalidRepo, "invalid repository %q; want HOST/OWNER/REPO", repo)
	}
	c, err := newREST(host)
	if err != nil {
		return "", op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", host, err)
	}
	op.Checking(ctx, "the Jobs' image in "+repo)
	job, found, err := templates.ReadFile(ctx, c, repo, templates.JobFile, "")
	if err != nil {
		if ctx.Err() != nil {
			return "", op.Errorf(op.CodeCancelled, "cancelled")
		}
		return "", op.Wrap(op.CodeRepoUnreadable, fmt.Errorf("read %s of %s for the Jobs' image: %w", templates.JobFile, repo, err))
	}
	if !found {
		ref, err := latest(ctx)
		if err != nil {
			code := op.Code(err)
			if code == "" {
				code = op.CodeImageUnresolved
			}
			return "", op.Wrap(code, fmt.Errorf("%s has no %s yet; resolving the image init would pin: %w", repo, templates.JobFile, err))
		}
		return ref, nil
	}
	refs := templates.ImageRefs(job)
	switch {
	case len(refs) == 0:
		return "", op.Errorf(op.CodeImageUnresolved, "%s of %s has no IMAGE_REF line, so the Jobs' image is unknown", templates.JobFile, repo)
	case len(refs) > 1:
		return "", op.Errorf(op.CodeImageUnresolved, "%s of %s has %d IMAGE_REF lines, so the Jobs' image is ambiguous", templates.JobFile, repo, len(refs))
	case !templates.ImagePattern.MatchString(refs[0]):
		return "", op.Errorf(op.CodeImageUnresolved, "IMAGE_REF %q in %s of %s is not ghcr.io/taco3064/nibfin@sha256:<digest>", refs[0], templates.JobFile, repo)
	}
	return refs[0], nil
}
