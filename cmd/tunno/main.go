package main

import (
	"fmt"
	"os"

	"github.com/Eilo-Dit/Tunno/internal/cli"
	"github.com/Eilo-Dit/Tunno/internal/connector"
	"github.com/Eilo-Dit/Tunno/internal/guard"
	"github.com/Eilo-Dit/Tunno/internal/model"
	"github.com/Eilo-Dit/Tunno/internal/vault"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.1.0"

func main() {
	deps := cli.Deps{
		Version: version,
		NewStore: func(dataDir string) (model.Store, error) {
			return vault.NewStore(dataDir)
		},
		NewGuard: func() model.Guard {
			return guard.NewChecker()
		},
		NewConnector: func() model.ConnectorManager {
			return connector.NewManager()
		},
	}

	root := cli.NewRootCmd(deps)
	if err := root.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
