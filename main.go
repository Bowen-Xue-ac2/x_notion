package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Bowen-Xue-ac2/x_notion/internal/cli"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/spf13/cobra"
)

func main() {
	// This client has its own interactive entry point. Skip Cobra's Windows
	// Explorer-launch hint, which otherwise scans processes on every REPL line.
	cobra.MousetrapHelpText = ""
	streams := console.Standard()
	if err := cli.New(streams).Execute(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(streams.Err, streams.Paint("203", "error"), console.Safe(err.Error()))
		os.Exit(1)
	}
}
