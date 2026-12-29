package cli

import (
	"errors"
	"fmt"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/Eilo-Dit/Tunno/internal/daemon"
	"github.com/Eilo-Dit/Tunno/internal/desktop"
	"github.com/Eilo-Dit/Tunno/internal/launcher"
	"github.com/Eilo-Dit/Tunno/internal/model"
	"github.com/Eilo-Dit/Tunno/internal/prompts"
	"github.com/spf13/cobra"
)

func newDaemonCmd(deps Deps, opts *rootOpts) *cobra.Command {
	cmd := &cobra.Command{Use: "daemon", Short: "Manage the local Tunno background daemon"}
	cmd.AddCommand(newDaemonRunCmd(deps, opts), newDaemonStatusCmd(opts), newDaemonStopCmd(opts), newDaemonRestartCmd(opts))
	return cmd
}

func newDaemonRunCmd(deps Deps, opts *rootOpts) *cobra.Command {
	var port int
	var noTray bool
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the Tunno daemon in the foreground",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dataDir, err := resolveDataDir(opts)
			if err != nil {
				return err
			}
			var store model.Store
			if deps.NewStore != nil {
				if store, err = deps.NewStore(dataDir); err != nil {
					return fmt.Errorf("init store: %w", err)
				}
				if store != nil {
					defer store.Close()
				}
			}
			var guard model.Guard
			if deps.NewGuard != nil {
				guard = deps.NewGuard()
			}
			var connMgr model.ConnectorManager
			if deps.NewConnector != nil {
				if connMgr = deps.NewConnector(); connMgr != nil {
					defer connMgr.Close()
					if setter, ok := connMgr.(interface {
						SetDefaultProxyProvider(func() (bool, string))
					}); ok && store != nil {
						setter.SetDefaultProxyProvider(func() (bool, string) {
							if st, err := store.GetSettings(); err == nil {
								return st.DefaultProxyEnabled, st.DefaultProxyURL
							}
							return false, ""
						})
					}
				}
			}

			useDesktop := desktop.Supported() && !noTray
			type readyInfo struct {
				port  int
				token string
			}
			readyCh := make(chan readyInfo, 1)

			var langMu sync.RWMutex
			currentLang := "auto"
			if store != nil {
				if st, err := store.GetSettings(); err == nil && st.Language != "" {
					currentLang = st.Language
				}
			}

			srvCfg := daemon.ServerConfig{
				Store: store, Guard: guard, Connector: connMgr,
				DataDir: dataDir, Version: deps.Version, Port: port,
			}
			if useDesktop {
				desktop.SetLanguage(currentLang)
				srvCfg.OnShowUI = func() bool { desktop.ShowWindow(); return true }
				srvCfg.OnSetTheme = desktop.SetTheme
				srvCfg.OnSetLanguage = func(lang string) {
					langMu.Lock()
					currentLang = lang
					langMu.Unlock()
					desktop.SetLanguage(lang)
				}
				srvCfg.OnReady = func(boundPort int, token string) {
					select {
					case readyCh <- readyInfo{boundPort, token}:
					default:
					}
				}
			}

			srv, err := daemon.NewServer(srvCfg)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			if !useDesktop {
				return srv.ListenAndServe(ctx)
			}

			srvErrCh := make(chan error, 1)
			go func() {
				srvErrCh <- srv.ListenAndServe(ctx)
				desktop.Quit()
			}()

			var info readyInfo
			select {
			case info = <-readyCh:
			case err := <-srvErrCh:
				return err
			case <-ctx.Done():
				return nil
			}

			uiURL := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", info.port, info.token)
			desktop.Run(ctx, desktop.Config{
				UIURL: uiURL, PromptText: prompts.CLIZeroConfigPrompt(), OnTerminalInput: srv.WritePTY,
				StatusText: func() string {
					tunnels := 0
					if connMgr != nil {
						tunnels = connMgr.ActiveTunnels()
					}
					langMu.RLock()
					lang := currentLang
					langMu.RUnlock()
					if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
						return fmt.Sprintf("Tunno · Running (%d active tunnels)", tunnels)
					}
					return fmt.Sprintf("Tunno · 运行中 (%d 条活跃隧道)", tunnels)
				},
				OnOpenBrowser: func() { _, _ = launcher.Open(uiURL, dataDir) },
				OnQuit:        func() { srv.RequestStop(); stop() },
			})
			return <-srvErrCh
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "TCP port on 127.0.0.1 (0 picks an ephemeral port)")
	cmd.Flags().BoolVar(&noTray, "no-tray", false, "Disable native system tray & desktop window runtime")
	return cmd
}

func newDaemonStatusCmd(opts *rootOpts) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show Tunno daemon status",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dataDir, err := resolveDataDir(opts)
			if err != nil {
				return err
			}
			st, err := daemon.ReadState(dataDir)
			if err != nil {
				if asJSON {
					return writeJSONOut(cmd.OutOrStdout(), map[string]any{"running": false})
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Daemon is not running.")
				return nil
			}
			status, err := daemon.NewClient(fmt.Sprintf("http://127.0.0.1:%d", st.Port), st.Token, "cli").DaemonStatus(cmd.Context())
			if err != nil {
				if asJSON {
					return writeJSONOut(cmd.OutOrStdout(), map[string]any{"running": false})
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Daemon is not running (stale daemon.json).")
				return nil
			}
			if asJSON {
				return writeJSONOut(cmd.OutOrStdout(), map[string]any{
					"running": true, "pid": status.PID, "port": status.Port, "uptime_sec": status.UptimeSec,
					"active_tunnels": status.ActiveTunnels, "version": status.Version, "data_dir": status.DataDir,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Daemon running (pid=%d, port=%d, uptime=%ds, active_tunnels=%d, version=%s)\n",
				status.PID, status.Port, status.UptimeSec, status.ActiveTunnels, status.Version)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output status as JSON")
	return cmd
}

func newDaemonStopCmd(opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the running Tunno daemon (falls back to terminating stale PID)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dataDir, err := resolveDataDir(opts)
			if err != nil {
				return err
			}
			stopped, err := daemon.ForceStop(cmd.Context(), dataDir)
			if err != nil {
				return errors.New("failed to stop daemon: " + err.Error())
			}
			if !stopped {
				fmt.Fprintln(cmd.OutOrStdout(), "Daemon is not running.")
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Daemon stopped.")
			return nil
		},
	}
}

func newDaemonRestartCmd(opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "restart",
		Short: "Stop any running/stale Tunno daemon and start a fresh instance",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dataDir, err := resolveDataDir(opts)
			if err != nil {
				return err
			}
			if _, err := daemon.ForceStop(cmd.Context(), dataDir); err != nil {
				return fmt.Errorf("stop existing daemon: %w", err)
			}
			st, err := daemon.EnsureRunning(cmd.Context(), dataDir)
			if err != nil {
				return fmt.Errorf("start daemon: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Daemon restarted (pid=%d, port=%d).\n", st.PID, st.Port)
			return nil
		},
	}
}
