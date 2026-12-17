package op

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// Codex is no longer a provider (Proposal R6.25). A station that was set up
// earlier may still carry a codex entry in nibfin-host's settings.json and
// the nibfin-home-codex login volume. station add and upgrade remove both
// while they align the station's settings (R5.107).
const (
	codexProvider = "codex"
	codexVolume   = "nibfin-home-codex"

	idCodexSettings = "provider:" + codexProvider
	idCodexVolume   = "volume:" + codexVolume
)

// dropCodex removes the codex entry from set, whatever its slots, and reports
// whether there was one. It runs before Convert, so the slots of an old-form
// codex entry never reach the station's count.
func dropCodex(set *runners.HostSettings) bool {
	if set == nil {
		return false
	}
	found := false
	for _, p := range set.Providers {
		if p.Name == codexProvider {
			found = true
		}
	}
	if found {
		set.RemoveProvider(codexProvider)
	}
	return found
}

// codexSteps plans the removal of the Codex leftovers: the settings entry of
// cur and the login volume. Each item appears only when its leftover exists.
// It only reads.
func codexSteps(ctx context.Context, h runnerHost, cur *runners.HostSettings, dir string) ([]Step, error) {
	var steps []Step
	if cur != nil && dropCodex(cur.Clone()) {
		steps = append(steps, codexSettingsStep(dir))
	}
	has, err := volumeExists(ctx, h, codexVolume)
	if err != nil {
		return nil, err
	}
	if has {
		steps = append(steps, codexVolumeStep())
	}
	return steps, nil
}

func codexSettingsStep(dir string) Step {
	return Step{ID: idCodexSettings, Action: "remove provider", Target: codexProvider, Detail: dir + "/settings.json; Codex is no longer supported", Current: "present", Next: "absent"}
}

func codexVolumeStep() Step {
	return Step{ID: idCodexVolume, Action: actDeleteVolume, Target: codexVolume, Detail: "Codex's login, once no codex job runs", Current: "present", Next: "absent"}
}

// deleteCodexVolume waits until no codex job of this station runs, then
// removes the volume without --force, so a volume a container still uses is
// refused and kept. A volume that is already gone counts as deleted.
func deleteCodexVolume(ctx context.Context, n *nfHost, h runnerHost, s Step) error {
	if err := n.waitIdle(ctx, s, codexProvider); err != nil {
		return err
	}
	code, stderr, err := quiet(ctx, h, "volume", "rm", codexVolume)
	if err != nil {
		return err
	}
	switch code {
	case 0, 1:
		return nil
	case 2:
		return Errorf(CodePodmanFailed, "podman volume rm %s: a container still uses it: %s; run the command again once it is no longer in use", codexVolume, stderr.String())
	}
	return Errorf(CodePodmanFailed, "podman volume rm %s exited with status %d: %s; run the command again once it is no longer in use", codexVolume, code, stderr.String())
}

// codexRemoved reports whether settings no longer name codex.
func codexRemoved(set *runners.HostSettings) bool {
	return set == nil || !dropCodex(set.Clone())
}

// readBackCodex sets the planned codex items from the read-back settings and
// the volume.
func readBackCodex(ctx context.Context, h runnerHost, checks *Checks, steps []Step, set *runners.HostSettings) (bool, error) {
	confirmed := true
	if s, ok := findID(steps, idCodexSettings); ok {
		gone := codexRemoved(set)
		confirmed = confirmed && gone
		checks.Set(s, gone, map[bool]string{true: "absent", false: "present"}[gone], "settings.json still names codex")
	}
	if s, ok := findID(steps, idCodexVolume); ok {
		has, err := volumeExists(ctx, h, codexVolume)
		if err != nil {
			return false, err
		}
		confirmed = confirmed && !has
		checks.Set(s, !has, presence(has), "the volume still exists")
	}
	return confirmed, nil
}
