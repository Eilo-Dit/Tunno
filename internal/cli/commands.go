package cli

import (
	"bufio"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/EiloPike/Tunno/internal/daemon"
	"github.com/EiloPike/Tunno/internal/launcher"
	agentmcp "github.com/EiloPike/Tunno/internal/mcp"
	"github.com/EiloPike/Tunno/internal/prompts"
	"github.com/spf13/cobra"
)

func runUI(cmd *cobra.Command, opts *rootOpts, noOpen, useBrowser bool) error {
	dataDir, err := resolveDataDir(opts)
	if err != nil {
		return err
	}
	st, err := daemon.EnsureRunning(cmd.Context(), dataDir)
	if err != nil {
		return err
	}
	uiURL := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", st.Port, st.Token)
	if noOpen {
		fmt.Fprintln(cmd.OutOrStdout(), uiURL)
		return nil
	}
	if !useBrowser {
		client := daemon.NewClient(fmt.Sprintf("http://127.0.0.1:%d", st.Port), st.Token, "cli")
		if handled, err := client.ShowUI(cmd.Context()); err == nil && handled {
			fmt.Fprintf(cmd.OutOrStdout(), "Tunno native window opened (menu bar tray active) at http://127.0.0.1:%d\n", st.Port)
			return nil
		}
	}
	res, err := launcher.Open(uiURL, dataDir)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Could not auto-launch browser: %v\nOpen manually: %s\n", err, uiURL)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Tunno UI opened (%s mode) at http://127.0.0.1:%d\n", res.Mode, st.Port)
	if res.Note != "" {
		fmt.Fprintln(cmd.OutOrStdout(), res.Note)
	}
	return nil
}

func newUICmd(opts *rootOpts) *cobra.Command {
	var noOpen, useBrowser bool
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Open the Tunno desktop web UI window",
		RunE:  func(cmd *cobra.Command, _ []string) error { return runUI(cmd, opts, noOpen, useBrowser) },
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Print the authenticated UI URL instead of launching a window")
	cmd.Flags().BoolVar(&useBrowser, "browser", false, "Open in Chromium/default browser instead of the native macOS window")
	return cmd
}

func newListCmd(opts *rootOpts) *cobra.Command {
	var connType, env string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List configured connections (never includes credentials)",
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, _ []string, client *daemon.Client) error {
			conns, err := client.ListConnections(cmd.Context(), connType, env)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSONOut(cmd.OutOrStdout(), conns)
			}
			if len(conns) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No connections configured. Run `tun ui` to add one.")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ALIAS\tTYPE\tENV\tACCESS\tENDPOINT\tBASTION\tDESCRIPTION")
			for _, c := range conns {
				bastion := c.BastionAlias
				if bastion == "" {
					bastion = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s:%d\t%s\t%s\n", c.Alias, c.Type, c.Env, c.AccessMode, c.Host, c.Port, bastion, c.Description)
			}
			return tw.Flush()
		}),
	}
	cmd.Flags().StringVar(&connType, "type", "", "Filter by type: ssh, ftp, clickhouse, mysql, postgres, redis")
	cmd.Flags().StringVar(&env, "env", "", "Filter by environment: dev, staging, prod")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func newExecCmd(opts *rootOpts) *cobra.Command {
	var timeout int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "exec <alias> <command>",
		Short: "Execute a shell command on a configured SSH connection",
		Args:  cobra.ExactArgs(2),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			res, err := client.SSHExec(cmd.Context(), args[0], args[1], timeout)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSONOut(cmd.OutOrStdout(), res)
			}
			if res.Stdout != "" {
				fmt.Fprint(cmd.OutOrStdout(), res.Stdout)
			}
			if res.Stderr != "" {
				fmt.Fprint(cmd.ErrOrStderr(), res.Stderr)
			}
			if res.Truncated && res.Hint != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "\n[truncated] %s\n", res.Hint)
			}
			if res.ExitCode != 0 {
				return fmt.Errorf("remote command exited with code %d", res.ExitCode)
			}
			return nil
		}),
	}
	cmd.Flags().IntVar(&timeout, "timeout", 30, "Command timeout in seconds (max 300)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output result as JSON")
	return cmd
}

func newSFTPCmd(opts *rootOpts) *cobra.Command {
	cmd := &cobra.Command{Use: "sftp", Short: "Upload or download files via SFTP/FTP"}
	var upJSON, dlJSON bool
	up := &cobra.Command{
		Use: "upload <alias> <local_path> <remote_path>", Short: "Upload a local file to a remote server", Args: cobra.ExactArgs(3),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			n, err := client.SFTPUpload(cmd.Context(), args[0], args[1], args[2])
			if err != nil {
				return err
			}
			if upJSON {
				return writeJSONOut(cmd.OutOrStdout(), map[string]any{"ok": true, "alias": args[0], "local_path": args[1], "remote_path": args[2], "bytes": n})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Uploaded %s -> %s:%s (%d bytes)\n", args[1], args[0], args[2], n)
			return nil
		}),
	}
	up.Flags().BoolVar(&upJSON, "json", false, "Output result as JSON")

	dl := &cobra.Command{
		Use: "download <alias> <remote_path> <local_path>", Short: "Download a file from a remote server", Args: cobra.ExactArgs(3),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			n, err := client.SFTPDownload(cmd.Context(), args[0], args[1], args[2])
			if err != nil {
				return err
			}
			if dlJSON {
				return writeJSONOut(cmd.OutOrStdout(), map[string]any{"ok": true, "alias": args[0], "remote_path": args[1], "local_path": args[2], "bytes": n})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Downloaded %s:%s -> %s (%d bytes)\n", args[0], args[1], args[2], n)
			return nil
		}),
	}
	dl.Flags().BoolVar(&dlJSON, "json", false, "Output result as JSON")
	cmd.AddCommand(up, dl)
	return cmd
}

func newRedisCmd(opts *rootOpts) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "redis <alias> <cmd> [args...]",
		Short: "Execute a Redis command on a configured Redis connection",
		Args:  cobra.MinimumNArgs(2),
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, args []string, client *daemon.Client) error {
			res, err := client.RedisExec(cmd.Context(), args[0], args[1:])
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSONOut(cmd.OutOrStdout(), res)
			}
			fmt.Fprintln(cmd.OutOrStdout(), res.Formatted)
			return nil
		}),
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output result as JSON")
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func newMCPCmd(deps Deps, opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start the Tunno MCP server over stdio (delegating to the local daemon)",
		RunE: withClient(opts, "mcp", func(_ *cobra.Command, _ []string, client *daemon.Client) error {
			return agentmcp.ServeStdio(&daemon.MCPBackendAdapter{Client: client}, deps.Version)
		}),
	}
}

func newInitRuleCmd() *cobra.Command {
	var target, dir string
	cmd := &cobra.Command{
		Use:   "init-rule",
		Short: "Generate AI agent rule/skill files (CLAUDE.md, AGENTS.md, Cursor .mdc, or SKILL.md)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			targets := []string{target}
			if strings.EqualFold(target, "all") {
				targets = prompts.RuleTargets()
			}
			for _, t := range targets {
				p, _, err := prompts.WriteRule(t, dir)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Generated %s rule: %s\n", t, p)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "target", "claude", "Target rule format: claude, cursor, agents, skill, or all")
	cmd.Flags().StringVar(&dir, "dir", ".", "Target directory to write the rule file into")
	return cmd
}

func newUnlockCmd(opts *rootOpts) *cobra.Command {
	var password string
	cmd := &cobra.Command{
		Use:   "unlock",
		Short: "Unlock the Tunno credential vault when master password lock is enabled",
		RunE: withClient(opts, "cli", func(cmd *cobra.Command, _ []string, client *daemon.Client) error {
			if password == "" {
				fmt.Fprint(cmd.ErrOrStderr(), "Master password: ")
				line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && len(line) == 0 {
					return fmt.Errorf("read password: %w", err)
				}
				password = strings.TrimRight(line, "\r\n")
			}
			st, err := client.VaultUnlock(cmd.Context(), password)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Vault unlocked (mode=%s, locked=%v)\n", st.Mode, st.Locked)
			return nil
		}),
	}
	cmd.Flags().StringVar(&password, "password", "", "Master password (if omitted, reads from stdin)")
	return cmd
}
