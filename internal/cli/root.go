package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/EiloPike/Tunno/internal/daemon"
	"github.com/EiloPike/Tunno/internal/model"
	"github.com/spf13/cobra"
)

// Deps supplies concrete backend constructors from cmd/tunno/main.go.
type Deps struct {
	Version      string
	NewStore     func(dataDir string) (model.Store, error)
	NewGuard     func() model.Guard
	NewConnector func() model.ConnectorManager
}

type rootOpts struct{ dataDir string }

// NewRootCmd constructs the root `tunno` / `tun` Cobra command tree.
func NewRootCmd(deps Deps) *cobra.Command {
	if deps.Version == "" {
		deps.Version = "0.1.0"
	}
	opts := &rootOpts{}
	root := &cobra.Command{
		Use:           "tunno",
		Aliases:       []string{"tun"},
		Short:         "Passwordless SSH, SFTP/FTP, ClickHouse, MySQL, PostgreSQL, and Redis proxy for AI Agents",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          func(cmd *cobra.Command, _ []string) error { return runUI(cmd, opts, false, false) },
	}
	root.PersistentFlags().StringVar(&opts.dataDir, "data-dir", "", "Override Tunno data directory (default ~/.tunno)")
	root.AddCommand(
		newUICmd(opts), newDaemonCmd(deps, opts), newListCmd(opts), newExecCmd(opts),
		newSFTPCmd(opts), newSQLCmd(opts), newSchemaCmd(opts), newRedisCmd(opts),
		newMCPCmd(deps, opts), newInitRuleCmd(), newUnlockCmd(opts), newVersionCmd(deps),
	)
	return root
}

func newVersionCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Tunno version",
		Run:   func(cmd *cobra.Command, _ []string) { fmt.Fprintf(cmd.OutOrStdout(), "tunno %s\n", deps.Version) },
	}
}

func resolveDataDir(opts *rootOpts) (string, error) {
	if opts != nil && opts.dataDir != "" {
		return opts.dataDir, nil
	}
	return daemon.DefaultDataDir()
}

func withClient(opts *rootOpts, source string, fn func(*cobra.Command, []string, *daemon.Client) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		dir, err := resolveDataDir(opts)
		if err != nil {
			return err
		}
		client, err := daemon.Connect(cmd.Context(), dir, source)
		if err != nil {
			return err
		}
		return fn(cmd, args, client)
	}
}

func writeJSONOut(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
