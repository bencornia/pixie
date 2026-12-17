// Command pixie sets up and programs the Ulanzi TC001 pixel clock.
package main

import (
	"context"
	"os"

	"github.com/charmbracelet/fang"

	"github.com/bencornia/pixie/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// main runs the pixie root command with fang.
func main() {
	if err := fang.Execute(context.Background(), cli.NewRoot(cli.SystemApp()),
		fang.WithVersion(version), fang.WithNotifySignal(os.Interrupt)); err != nil {
		os.Exit(1)
	}
}
