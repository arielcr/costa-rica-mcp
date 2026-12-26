package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const terminalHint = "costa-rica-mcp: serving MCP on stdin. To add it to Claude Code: claude mcp add costa-rica -- costa-rica-mcp"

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
	ran := make(chan error, 1)
	go func() {
		ran <- s.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	}()
	var err error
	select {
	case err = <-ran:
	case <-ctx.Done():
		// Run would wait for the calls in flight, and the SDK drops their
		// answers anyway. The end of the process ends the session.
		return nil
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
