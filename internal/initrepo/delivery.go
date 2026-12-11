package initrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

const (
	// configFile is the repository's own Nibfin configuration.
	configFile = ".nibfin/settings.json"
	// oldConfigFile is the former configuration at the root. It is no longer
	// read; a repository that has only this file is told to move it (Proposal
	// R7.2).
	oldConfigFile = ".nibfin.json"
)

// deliveryMode reads configFile on the default branch and says whether the
// repository uses after-merge delivery, where Nibfin does not wait for PR CI.
// Only "waitForCi": true selects the traditional mode, which does wait. A file
// that cannot be parsed counts as after-merge mode, and note says why. So does
// a repository that has only oldConfigFile, whose content is not parsed. When
// a read itself fails, no mode is guessed and the error is returned.
func (i *initRepo) deliveryMode(ctx context.Context) (afterMerge bool, note string, err error) {
	data, found, err := i.readConfig(ctx, configFile)
	var invalid invalidFile
	switch {
	case errors.As(err, &invalid):
	case err != nil:
		return false, "", err
	case !found:
		_, old, err := i.readConfig(ctx, oldConfigFile)
		switch {
		case errors.As(err, &invalid):
		case err != nil:
			return false, "", err
		case !old:
			return true, "", nil
		}
		return true, fmt.Sprintf("%s at the root of %s of %s is no longer read; move it to %s. Until then init counts the repository as after-merge mode and adds no required status check because of it", oldConfigFile, i.info.DefaultBranch, i.p.Repo, configFile), nil
	default:
		var wait bool
		if wait, err = waitForCi(data); err == nil {
			return !wait, "", nil
		}
	}
	return true, fmt.Sprintf("%s on %s of %s cannot be parsed (%v), so init adds no required status check because of it", configFile, i.info.DefaultBranch, i.p.Repo, err), nil
}

// invalidFile is why a path GitHub answers does not hold a readable file.
type invalidFile struct{ error }

// readConfig reads path on the default branch. An answer that is no readable
// file is an invalidFile; any other error is a failed read.
func (i *initRepo) readConfig(ctx context.Context, path string) (data []byte, found bool, err error) {
	data, found, err = templates.ReadFile(ctx, i.client, i.p.Repo, path, i.info.DefaultBranch)
	// GitHub answers a directory with a list, which does not decode as a file.
	var notFile *json.UnmarshalTypeError
	switch {
	case errors.As(err, &notFile):
		err = invalidFile{errors.New("it is not a file")}
	case errors.Is(err, templates.ErrContent):
		err = invalidFile{err}
	case err != nil:
		err = workflowpr.ReadErr(fmt.Sprintf("read %s at %s of %s", path, i.info.DefaultBranch, i.p.Repo), err)
	}
	return data, found, err
}

// waitForCi reads the boolean "waitForCi" of the configuration; absent means
// false. The key is matched exactly.
func waitForCi(data []byte) (bool, error) {
	var config map[string]json.RawMessage
	if err := json.Unmarshal(data, &config); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return false, errors.New("it is not a JSON object")
		}
		return false, err
	}
	if config == nil {
		return false, errors.New("it is not a JSON object")
	}
	raw, ok := config["waitForCi"]
	if !ok {
		return false, nil
	}
	var wait *bool
	if err := json.Unmarshal(raw, &wait); err != nil || wait == nil {
		return false, errors.New("waitForCi is not a boolean")
	}
	return *wait, nil
}
