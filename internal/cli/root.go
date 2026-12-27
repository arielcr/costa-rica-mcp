// Package cli wires the costa-rica-mcp command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// usageError is a mistake of the caller that cobra can't see, such as a bad
// variable of the environment.
type usageError struct{ error }

// Execute runs the command line of this process and returns its exit code.
func Execute() int {
	return run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// run runs one command line and returns its exit code.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)

	// Cobra parses the flags and checks the arguments before this hook, so an
	// error that comes earlier is the caller's mistake. It checks required flags
	// and flag groups after it: a command that has them must set the code again.
	code := exitUsage
	root.PersistentPreRun = func(*cobra.Command, []string) { code = exitFailure }

	if err := root.ExecuteContext(ctx); err != nil {
		// Nothing is left to do if stderr itself fails.
		_, _ = fmt.Fprintf(stderr, "costa-rica-mcp: %v\n", err)
		var usage usageError
		if errors.As(err, &usage) {
			return exitUsage
		}
		return code
	}
	return exitOK
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "costa-rica-mcp",
		Short: "Official Costa Rican public data for AI agents, over MCP",
		Long: "Official Costa Rican public data for AI agents, over MCP.\n\n" +
			"Without a command it serves over stdio, for an MCP client to run.",
		RunE: serveStdio,
		// run prints the error, once. Usage text would go to stdout.
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.AddCommand(newServeCmd(nil), newVersionCmd())

	// Cobra's help command answers an unknown topic on stdout and succeeds.
	root.InitDefaultHelpCmd()
	for _, cmd := range root.Commands() {
		if cmd.Name() == "help" {
			cmd.Args = helpTopic
		}
	}
	return root
}

// helpTopic rejects a help topic that names no command.
func helpTopic(cmd *cobra.Command, args []string) error {
	_, rest, err := cmd.Root().Find(args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("unknown help topic %q", strings.Join(args, " "))
	}
	return nil
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "costa-rica-mcp %s\n", version())
			return err
		},
	}
}

// buildVersion is set with -ldflags "-X <module>/internal/cli.buildVersion=v1.2.3".
var buildVersion string

// version returns the version set by the linker, else the module version of
// the build, such as the tag given to "go install", else "dev".
func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
