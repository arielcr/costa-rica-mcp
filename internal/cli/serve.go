package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/arielcr/costa-rica-mcp/internal/config"
	"github.com/arielcr/costa-rica-mcp/internal/server"
)

// drainTimeout is how long a stop waits for the requests in flight: the time
// that a request gets.
const drainTimeout = 25 * time.Second

// newServeCmd is the remote server. transport is nil except in tests.
func newServeCmd(transport http.RoundTripper) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve over Streamable HTTP, to anyone who can reach the address",
		Long: "Serve over Streamable HTTP, without sign-in, to anyone who can reach the address.\n\n" +
			"Run only one instance: the limits towards the sources and the cache live in memory,\n" +
			"so every extra instance sends them as many requests again.\n\n" +
			"Each flag also has a variable, such as COSTA_RICA_MCP_PUBLIC_HOST for --public-host.\n" +
			"The flag wins.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return serveHTTP(cmd, transport) },
	}
	flags := cmd.Flags()
	flags.String("addr", config.DefaultAddr, "host:port to listen on")
	flags.String("public-host", "", "name the server is reached by, the only one accepted besides the loopback ones")
	flags.Int("trusted-proxies", 0, "proxies in front, to read the client's address from X-Forwarded-For")
	flags.Int("hacienda-rps", config.MaxHaciendaPerSecond, "requests per second to Hacienda, 1 or 2")
	flags.Bool("bccr", false, "serve the BCCR's data too, with BCCR_TOKEN. Needs the authorization of the BCCR")
	return cmd
}

// serveHTTP serves until the process is asked to stop, and then lets the
// requests in flight finish.
func serveHTTP(cmd *cobra.Command, transport http.RoundTripper) error {
	c, err := config.Remote(func(name string) (string, bool) {
		f := cmd.Flags().Lookup(name)
		return f.Value.String(), f.Changed
	}, os.LookupEnv)
	if err != nil {
		return usageError{err}
	}
	log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
	s, err := remoteServer(log, transport, c)
	if err != nil {
		return err
	}

	// Before listening, so that no signal finds the process without it.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.Addr)
	if errors.Is(err, context.Canceled) {
		return nil // asked to stop while it looked the address up
	}
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	log.Info("serving over HTTP. Run only one instance: the limits and the cache live in memory",
		"addr", l.Addr().String(), "version", version(), "bccr", c.BCCROnRemote)
	srv := server.NewHTTPServer(s, server.HTTPConfig{PublicHost: c.PublicHost, TrustedProxies: c.TrustedProxies, Log: log})
	return serveUntil(ctx, stop, srv, l, log)
}

// serveUntil serves on l until ctx ends, and then lets the requests in flight
// finish. stop gives the signals back to the system.
func serveUntil(ctx context.Context, stop func(), srv *http.Server, l net.Listener, log *slog.Logger) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	stop() // from now on, a signal ends the process at once
	log.Info("stopping, after the requests in flight")

	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		log.Warn("stopped with requests still in flight")
		_ = srv.Close() // the process ends anyway
	}
	return nil
}

// remoteServer is the MCP server of the serve command. A token alone does
// nothing there, so that a leftover variable can't start serving the BCCR's
// data to the public.
func remoteServer(log *slog.Logger, transport http.RoundTripper, c config.Config) (*mcp.Server, error) {
	token := c.BCCRToken
	if !c.BCCROnRemote && token != "" {
		log.Warn("BCCR_TOKEN is ignored without --bccr")
		token = ""
	}
	return newServer(log, transport, c.HaciendaPerSecond, token)
}
