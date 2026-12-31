package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

// runDalanTunnel is the process behind the Dalan tunnels of a server.
func runDalanTunnel(args []string) {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: x-ui dalan <config.json>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := dalan.Serve(ctx, args[0]); err != nil {
		fmt.Fprintln(os.Stderr, "dalan:", err)
		os.Exit(1)
	}
}
