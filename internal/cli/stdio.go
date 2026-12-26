package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const terminalHint = "costa-rica-mcp: serving MCP on stdin. To add it to Claude Code: claude mcp add costa-rica -- costa-rica-mcp"

// stopGrace is how long the calls in flight have to answer after a stop signal.
const stopGrace = time.Second

// serveStdio serves one client until it closes stdin or the process is asked
// to stop. Only the protocol writes to stdout.
func serveStdio(cmd *cobra.Command, _ []string) error {
	stdin, stderr := cmd.InOrStdin(), cmd.ErrOrStderr()
	s, err := newServer(slog.New(slog.NewTextHandler(stderr, nil)), nil)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second signal ends the process at once

	// Someone who runs it by hand would otherwise see nothing happen.
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		cmd.PrintErrln(terminalHint)
	}

	return serve(ctx, s, stdin, cmd.OutOrStdout())
}

// serve serves one client until it closes stdin or ctx ends.
func serve(ctx context.Context, s *mcp.Server, stdin io.Reader, stdout io.Writer) error {
	var inFlight atomic.Int32
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			inFlight.Add(1)
			defer inFlight.Add(-1)
			return next(ctx, method, req)
		}
	})

	ran := make(chan error, 1)
	go func() {
		// Run must not see ctx end: it would close the session, which drops the
		// answers still to come and waits for their handlers.
		ran <- s.Run(context.WithoutCancel(ctx), &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	}()
	var err error
	select {
	case err = <-ran:
	case <-ctx.Done():
		if inFlight.Load() > 0 {
			select {
			case <-ran:
			case <-time.After(stopGrace):
			}
		}
		return nil // the end of the process ends the session
	}

	var ioError *fs.PathError
	switch {
	case err == nil || ctx.Err() != nil: // a clean end, or it was asked to stop
		return nil
	case errors.As(err, &ioError):
		return err
	}
	// The SDK's text quotes what it couldn't read, and that can be an ID.
	return errors.New("the client sent an invalid message")
}

// nopWriteCloser keeps the transport from closing a stream it didn't open.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
