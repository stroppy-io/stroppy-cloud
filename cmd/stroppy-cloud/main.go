// Command stroppy-cloud is the product server: SPA, HTTP API, tenants and
// everything that talks to Graphene on their behalf. Two subcommands serve
// the package platform: `pack` (the author's tool) and `pack-exec` (the
// Starlark worker the server's executor pool spawns).
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/stroppy-io/stroppy-cloud/cmd/stroppy-cloud/application"
	"github.com/stroppy-io/stroppy-cloud/internal/cli"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "stroppy-cloud:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()

	switch {
	case len(os.Args) > 1 && os.Args[1] == exec.Subcommand:
		return exec.Main(os.Args[2:], os.Stdin, os.Stdout)
	case len(os.Args) > 1 && os.Args[1] == "pack":
		return cli.Pack(os.Args[2:], os.Stdout, os.Stderr)
	}
	app, err := application.New(ctx)
	if err != nil {
		return err
	}
	return app.Run(ctx)
}
