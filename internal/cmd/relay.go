package cmd

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/relay"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

func init() { op.RelayVersion = version }

// newRelayCommand is the hidden subcommand that the systemd user service of
// the MCP command relay runs (Proposal R14.15). It is no command for a person:
// it is hidden and declares no Dashboard field or API route (R5.23). It reads
// only the requests in commands/ of the given user's station and runs the
// fixed gh nibfin commands MCP sends, as that user and only while gh's
// current account is that user.
func newRelayCommand() *cobra.Command {
	var user int64
	c := &cobra.Command{
		Use:    "relay --user <user id>",
		Short:  "Run the commands MCP relays to this host (started by the relay's systemd unit)",
		Hidden: true,
		Args:   wrapArgs(cobra.NoArgs),
		RunE: func(c *cobra.Command, _ []string) error {
			if user <= 0 {
				return op.Errorf(op.CodeInvalidArgument, "--user is the GitHub user id of the station's owner")
			}
			gh := os.Getenv("GH_PATH")
			if !filepath.IsAbs(gh) {
				return op.Errorf(op.CodeInvalidArgument, "GH_PATH is not an absolute path to gh; install the relay again with gh nibfin upgrade")
			}
			dir, err := relay.HostDir(user)
			if err != nil {
				return op.Wrap(op.CodeInvalidArgument, err)
			}
			ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if err := relay.New(user, dir, gh, setup.OwnerCheck).Serve(ctx); err != nil && ctx.Err() == nil {
				return op.Errorf(op.CodeStationInstallFailed, "relay: %v", err)
			}
			return nil
		},
	}
	c.Flags().Int64Var(&user, "user", 0, "GitHub user id of the station's owner")
	return c
}
