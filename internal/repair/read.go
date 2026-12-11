// Package repair reads what status still takes from Core's comments with the
// gh login: the choice comment in which Core reports how applying a decision
// went (Proposal R4.51), and the job a comment names as its run record
// (R4.59). The repair record of a pending Issue is read by the Nibfin Worker
// (R5.20). The formats are Core's (nibfin-core src/stages/choice.ts and the
// "Chosen option" section of src/stages/README.md); gh-nibfin writes none.
package repair

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Comment is one Issue comment as read.
type Comment struct {
	ID        int64
	URL       string
	Body      string
	AuthorID  int64
	CreatedAt time.Time
}

// newerThan orders comments by creation time, then id.
func (c Comment) newerThan(o Comment) bool {
	if !c.CreatedAt.Equal(o.CreatedAt) {
		return c.CreatedAt.After(o.CreatedAt)
	}
	return c.ID > o.ID
}

type eventJSON struct {
	Event     string `json:"event"`
	CreatedAt string `json:"created_at"`
	Actor     *struct {
		ID int64 `json:"id"`
	} `json:"actor"`
	Label *struct {
		Name string `json:"name"`
	} `json:"label"`
}

type commentJSON struct {
	ID   int64 `json:"id"`
	User *struct {
		ID int64 `json:"id"`
	} `json:"user"`
	Body      string `json:"body"`
	HTMLURL   string `json:"html_url"`
	CreatedAt string `json:"created_at"`
}

const perPage = 100

// ReadChoice pages through the events and comments of the Issue at issuePath
// (repos/OWNER/REPO/issues/N), with get reading one REST path. Core's account
// is the actor of the latest labeled event for pending; its oldest comment
// starting with the choice marker, the one Core keeps updating, is the choice
// comment, nil when there is none. A comment or event without a parseable
// time is skipped. Without a labeled event for pending no comment is read.
func ReadChoice(ctx context.Context, get func(ctx context.Context, path string, v any) error, issuePath string) (*Comment, error) {
	var actor int64
	var at time.Time
	for page := 1; ; page++ {
		var events []eventJSON
		if err := get(ctx, fmt.Sprintf("%s/events?per_page=%d&page=%d", issuePath, perPage, page), &events); err != nil {
			return nil, fmt.Errorf("read the events: %w", err)
		}
		for _, e := range events {
			if e.Label == nil || e.Actor == nil || e.Event != "labeled" || !strings.EqualFold(e.Label.Name, "pending") {
				continue
			}
			t, err := time.Parse(time.RFC3339, e.CreatedAt)
			if err == nil && (actor == 0 || !t.Before(at)) {
				actor, at = e.Actor.ID, t
			}
		}
		if len(events) < perPage {
			break
		}
	}
	if actor == 0 {
		return nil, nil
	}
	var choice *Comment
	for page := 1; ; page++ {
		var comments []commentJSON
		if err := get(ctx, fmt.Sprintf("%s/comments?per_page=%d&page=%d", issuePath, perPage, page), &comments); err != nil {
			return nil, fmt.Errorf("read the comments: %w", err)
		}
		for _, j := range comments {
			created, err := time.Parse(time.RFC3339, j.CreatedAt)
			if err != nil || j.User == nil || j.User.ID != actor || !strings.HasPrefix(j.Body, ChoiceMarker) {
				continue
			}
			c := Comment{ID: j.ID, URL: j.HTMLURL, Body: j.Body, AuthorID: j.User.ID, CreatedAt: created}
			if choice == nil || choice.newerThan(c) {
				choice = &c
			}
		}
		if len(comments) < perPage {
			return choice, nil
		}
	}
}
