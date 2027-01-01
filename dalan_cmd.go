package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
)

// runDalanTunnel is the process behind the Dalan tunnels of a server.
func runDalanTunnel(args []string) { serveTunnels("dalan", dalan.Serve, args) }

// runDNSTunnel is the process behind the Master DNS tunnels of a server.
func runDNSTunnel(args []string) { serveTunnels("dnstunnel", dnstunnel.Serve, args) }

func serveTunnels(name string, serve func(ctx context.Context, path string) error, args []string) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "usage: x-ui %s <config.json>\n", name)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}
