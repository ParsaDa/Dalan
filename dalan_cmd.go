package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

// runDalanTunnel is the process behind one end of a Dalan tunnel.
func runDalanTunnel(args []string) {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: x-ui dalan <config.json>")
		os.Exit(2)
	}
	cfg, err := dalan.Load(args[0])
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = dalan.Run(ctx, cfg)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dalan:", err)
		os.Exit(1)
	}
}
