package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	perPage = 100
	// maxPages bounds the assigned-Issues probe at 1,000 Issues, the most
	// the person view's search returns.
	maxPages = 10
)

// probe is one conditional GET with fixed parameters: the open Issues with
// one label (scope or request) assigned to the gh user. The /issues list
// ANDs its labels, so each label has its own probe. It keeps each page's
// last ETag, so an unchanged answer is a 304.
type probe struct {
	label string

	pages []page
	// wait is the ticks between checks, from max(30 s, x-poll-interval);
	// due counts down to the next check.
	wait, due int
	// ok is when the probe last checked successfully; zero before.
	ok time.Time
	// stopped is a 404: the probe polls nothing until the next snapshot.
	stopped bool
	// missed is a failure before any answer: the first answer then counts
	// as a change, not as a baseline.
	missed bool
	// failing is set while the last check failed; no checked is sent then.
	failing bool
}

type page struct {
	etag  string
	count int
}

func (p *probe) id() string { return "assigned " + p.label }

func (p *probe) path(n int) string {
	q := url.Values{
		"filter": {"assigned"}, "state": {"open"}, "labels": {p.label},
		"sort": {"created"}, "direction": {"asc"},
		"per_page": {fmt.Sprint(perPage)}, "page": {fmt.Sprint(n)},
	}
	return "issues?" + q.Encode()
}

func (p *probe) what() string { return "the open " + p.label + " Issues assigned to you" }

// outcome is what one check found.
type outcome struct {
	// full asks for a full person-view read.
	full bool
	// retry is a failure's Retry-After; zero when none.
	retry time.Duration
	err   *op.Error
}

// check sends the probe's conditional GETs. A probe without a previous
// answer only records one (its baseline).
func (p *probe) check(ctx context.Context, g getter, now time.Time) outcome {
	var out outcome
	report := len(p.pages) > 0 || p.missed
	fail := func(err error) outcome {
		if notFound(err) {
			p.stopped = true
			out.err = nil
			return out
		}
		out.err = checkErr(p.what(), err)
		if len(p.pages) == 0 {
			p.missed = true
		}
		out.retry = retryAfter(err, now)
		return out
	}
	var poll time.Duration
	var pages []page
	changed := false
	for n := 1; ; n++ {
		etag := ""
		if n <= len(p.pages) {
			etag = p.pages[n-1].etag
		}
		a, err := g.get(ctx, p.path(n), etag)
		if err != nil {
			return fail(err)
		}
		poll = max(poll, a.poll)
		pg := page{etag: a.etag}
		if a.status == 304 && n <= len(p.pages) {
			pg.count = p.pages[n-1].count
		} else {
			changed = true
			var items []json.RawMessage
			if err := json.Unmarshal(a.body, &items); err != nil {
				return fail(fmt.Errorf("unexpected answer: %v", err))
			}
			pg.count = len(items)
		}
		pages = append(pages, pg)
		if pg.count < perPage || n == maxPages {
			break
		}
	}
	if len(pages) != len(p.pages) && len(p.pages) > 0 {
		changed = true
	}
	out.full = changed && report

	p.pages, p.missed = pages, false
	p.wait = ticksFor(max(interval, poll))
	p.due = p.wait
	p.ok = now
	return out
}

// ticksFor is d in whole ticks, at least one.
func ticksFor(d time.Duration) int {
	n := int((d + interval - 1) / interval)
	return max(n, 1)
}
