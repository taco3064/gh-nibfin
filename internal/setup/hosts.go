package setup

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what station add, station remove, login and init need of the
// Worker side (Proposal R5.29, R5.32, R5.104): the current gh user, the shared
// Worker's host endpoints and the attested image. It implements op.NibfinSide.

// latestImage resolves the attested image; tests replace it.
var latestImage = image.Latest

// HostSide implements op.NibfinSide; internal/cmd sets op.Nibfin to it.
type HostSide struct{}

// Caller reads the current gh user.
func (HostSide) Caller(ctx context.Context) (op.Caller, error) {
	gh, err := newGitHub()
	if err != nil {
		return op.Caller{}, err
	}
	login, id, err := ReadUser(ctx, gh)
	if err != nil {
		return op.Caller{}, err
	}
	return op.Caller{Login: login, ID: id}, nil
}

// Image is the latest attested image.
func (HostSide) Image(ctx context.Context) (string, error) { return latestImage(ctx) }

// WorkerURL is the built-in Worker.
func (HostSide) WorkerURL() string { return nibfinapp.Current().WorkerURL }

// withToken calls use with the App user token of the current gh user.
func withToken(ctx context.Context, o op.AuthIO, use func(token string) error) error {
	gh, err := newGitHub()
	if err != nil {
		return err
	}
	_, err = appauth.With(ctx, gh, appauth.IO{Terminal: o.Terminal, Interact: o.Interact}, use)
	return err
}

// Installations are the user's installations as the Worker lists them.
func (HostSide) Installations(ctx context.Context, o op.AuthIO) ([]op.Installation, error) {
	var out []op.Installation
	err := withToken(ctx, o, func(token string) error {
		list, _, err := nibfinapp.Installations(ctx, token)
		out = []op.Installation{}
		for _, x := range list {
			out = append(out, op.Installation{ID: x.ID, Login: x.Login, Type: x.Type, Repos: x.Repos})
		}
		return err
	})
	return out, err
}

// ReadExclusion reads the exclusion state of an Issue with the App user token.
func (HostSide) ReadExclusion(ctx context.Context, o op.AuthIO, repo string, issue int) (e op.Exclusion, err error) {
	err = withToken(ctx, o, func(token string) (err error) {
		e, err = nibfinapp.ExclusionRead(ctx, token, repo, issue)
		return err
	})
	return e, err
}

// AnswerExclusion answers a repair record with the App user token.
func (HostSide) AnswerExclusion(ctx context.Context, o op.AuthIO, reply op.ExclusionReply) (a op.ExclusionAnswered, err error) {
	err = withToken(ctx, o, func(token string) (err error) {
		a, err = nibfinapp.ExclusionAnswer(ctx, token, reply)
		return err
	})
	return a, err
}

// RegisterHost registers the host with the App user token.
func (HostSide) RegisterHost(ctx context.Context, o op.AuthIO, id int64, name string) (key string, err error) {
	err = withToken(ctx, o, func(token string) (err error) {
		key, err = nibfinapp.RegisterHost(ctx, token, id, name)
		return err
	})
	return key, err
}

// RegisterHostWithCode registers the host with a registration code.
func (HostSide) RegisterHostWithCode(ctx context.Context, id int64, name, code string) (string, error) {
	return nibfinapp.RegisterHostWithCode(ctx, id, name, code)
}

// KeyValid reports whether the Worker accepts the host key.
func (HostSide) KeyValid(ctx context.Context, id int64, key string) (bool, error) {
	return nibfinapp.KeyValid(ctx, id, key)
}

// RevokeSelf revokes the host key.
func (HostSide) RevokeSelf(ctx context.Context, id int64, key string) error {
	return nibfinapp.RevokeSelf(ctx, id, key)
}
