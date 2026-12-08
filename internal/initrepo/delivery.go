package initrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

// configFile is the repository's own Nibfin configuration, at its root.
const configFile = ".nibfin.json"

// deliveryMode reads configFile on the default branch and says whether the
// repository uses after-merge delivery, where Nibfin does not wait for PR CI.
// Only "waitForCi": true selects the traditional mode, which does wait. A file
// that cannot be parsed counts as after-merge mode, and note says why. When
// the read itself fails, no mode is guessed and the error is returned.
func (i *initRepo) deliveryMode(ctx context.Context) (afterMerge bool, note string, err error) {
	data, found, err := templates.ReadFile(ctx, i.client, i.p.Repo, configFile, i.info.DefaultBranch)
	// GitHub answers a directory with a list, which does not decode as a file.
	var notFile *json.UnmarshalTypeError
	switch {
	case errors.As(err, &notFile):
		err = errors.New("it is not a file")
	case errors.Is(err, templates.ErrContent):
	case err != nil:
		return false, "", workflowpr.ReadErr(fmt.Sprintf("read %s at %s of %s", configFile, i.info.DefaultBranch, i.p.Repo), err)
	case !found:
		return true, "", nil
	default:
		var wait bool
		if wait, err = waitForCi(data); err == nil {
			return !wait, "", nil
		}
	}
	return true, fmt.Sprintf("%s on %s of %s cannot be parsed (%v), so init adds no required status check because of it", configFile, i.info.DefaultBranch, i.p.Repo, err), nil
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
