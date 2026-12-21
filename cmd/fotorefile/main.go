package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/evsamsonov/fotorefile/internal/cli"
)

func main() {
	os.Exit(run())
}

func run() int {
	// Ctrl+C cancels the running command; commands leave their work resumable.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cli.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return cli.ExitCode(err)
	}
	return 0
}
