package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	code := run(t.Context(), []string{"version"}, strings.NewReader(""), &out, io.Discard)
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^costa-rica-mcp \S+\n$`, out.String())
}

func TestVersionSetByTheLinker(t *testing.T) {
	old := buildVersion
	t.Cleanup(func() { buildVersion = old })
	buildVersion = "v9.8.7"

	var out bytes.Buffer
	code := run(t.Context(), []string{"version"}, strings.NewReader(""), &out, io.Discard)
	assert.Equal(t, 0, code)
	assert.Equal(t, "costa-rica-mcp v9.8.7\n", out.String())
}

func TestHelp(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no arguments", []string{}},
		{"flag", []string{"--help"}},
		{"command", []string{"help"}},
		{"command help", []string{"help", "version"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run(t.Context(), tt.args, strings.NewReader(""), &out, &errOut)
			assert.Equal(t, 0, code)
			assert.Contains(t, out.String(), "Usage:")
			assert.Empty(t, errOut.String())
		})
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown command", []string{"bogus"}, `unknown command "bogus"`},
		{"unknown flag", []string{"--bogus"}, "unknown flag: --bogus"},
		{"unknown flag of a command", []string{"version", "--bogus"}, "unknown flag: --bogus"},
		{"unknown argument", []string{"version", "bogus"}, `unknown command "bogus"`},
		{"unknown help topic", []string{"help", "bogus"}, `unknown command "bogus"`},
		{"extra help topic", []string{"help", "version", "bogus"}, `unknown help topic "version bogus"`},
		{"no completion command", []string{"completion"}, `unknown command "completion"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run(t.Context(), tt.args, strings.NewReader(""), &out, &errOut)
			assert.Equal(t, 2, code)
			assert.Contains(t, errOut.String(), tt.want)
			assert.Empty(t, out.String())
		})
	}
}

// A command that fails once it runs was used correctly, so it isn't a usage error.
func TestFailureAfterParsing(t *testing.T) {
	var errOut bytes.Buffer
	code := run(t.Context(), []string{"version"}, strings.NewReader(""), brokenWriter{}, &errOut)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut.String(), "broken pipe")
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }
