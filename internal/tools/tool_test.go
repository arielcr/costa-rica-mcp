package tools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/server"
	"github.com/arielcr/costa-rica-mcp/internal/territory"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// connect serves the tools and returns a client session and the server's log.
func connect(t *testing.T, served ...tools.Tool) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	clientSide, serverSide := mcp.NewInMemoryTransports()
	srv := server.New("test", slog.New(slog.NewTextHandler(&log, nil)), served...)
	ss, err := srv.Connect(t.Context(), serverSide, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), clientSide, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, cs.Close())
		assert.NoError(t, ss.Wait())
	})
	return cs, &log
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	return res
}

// text returns the only content of a result, which must be text.
func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.Len(t, res.Content, 1)
	content, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return content.Text
}

// structured returns the structured content of a successful result.
func structured(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	require.False(t, res.IsError, text(t, res))
	got, ok := res.StructuredContent.(map[string]any)
	require.True(t, ok)
	return got
}

type failInput struct{}

type failOutput struct {
	Done bool `json:"done"`
}

func failing(err func(context.Context) error) tools.Tool {
	return tools.Define(&mcp.Tool{Name: "fail"}, func(ctx context.Context, _ failInput) (failOutput, error) {
		return failOutput{}, err(ctx)
	})
}

func TestErrorsAreJSON(t *testing.T) {
	const internal = `{"kind":"internal","message":"something failed inside this server. It is a bug, so please report it"}`
	tests := map[string]struct {
		err  error
		want string
		log  string // only in the log
	}{
		"every field": {
			err: &domain.Error{
				Kind: domain.KindBusy, Message: "too many requests", Source: "Ministerio de Hacienda",
				RetryAfter: 1500 * time.Millisecond,
			},
			want: `{"kind":"busy","message":"too many requests","source":"Ministerio de Hacienda","retry_after_seconds":2}`,
		},
		"nothing to add": {
			err:  fmt.Errorf("look up: %w", &domain.Error{Kind: domain.KindNotFound, Message: "no such record"}),
			want: `{"kind":"not_found","message":"no such record"}`,
		},
		"a bug": {
			err:  errors.New("index out of range in the parser"),
			want: internal,
			log:  "index out of range in the parser",
		},
		"a bug that says so": {
			err:  &domain.Error{Kind: domain.KindInternal, Message: "the table is empty"},
			want: internal,
			log:  "the table is empty",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, log := connect(t, failing(func(context.Context) error { return tt.err }))

			res := call(t, cs, "fail", nil)

			assert.True(t, res.IsError)
			assert.JSONEq(t, tt.want, text(t, res))
			assert.Nil(t, res.StructuredContent)
			if tt.log != "" {
				assert.Contains(t, log.String(), tt.log)
			}
		})
	}
}

func TestDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cs, _ := connect(t, failing(func(ctx context.Context) error {
			<-ctx.Done()
			return fmt.Errorf("get the page: %w", ctx.Err())
		}))
		start := time.Now()

		res := call(t, cs, "fail", nil)

		assert.Equal(t, 20*time.Second, time.Since(start))
		assert.True(t, res.IsError)
		assert.Contains(t, text(t, res), `"kind":"source_unavailable"`)
	})
}

// A call that the client gave up on says nothing about a source.
func TestCanceled(t *testing.T) {
	tests := map[string]func(context.Context) error{
		"the context's error": func(ctx context.Context) error { return fmt.Errorf("get the page: %w", ctx.Err()) },
		"an adapter's error": func(context.Context) error {
			return &domain.Error{Kind: domain.KindSourceUnavailable, Message: "the request failed"}
		},
	}
	for name, failure := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cs, log := connect(t, failing(func(ctx context.Context) error {
					<-ctx.Done()
					return failure(ctx)
				}))
				ctx, cancel := context.WithCancel(t.Context())
				time.AfterFunc(time.Second, cancel)

				_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "fail"})
				require.ErrorIs(t, err, context.Canceled)
				synctest.Wait()

				assert.Contains(t, log.String(), "outcome=canceled")
				assert.NotContains(t, log.String(), "level=ERROR")
			})
		})
	}
}

type badOutput struct {
	Name badName `json:"name"`
}

// badName marshals as a number although its schema says it is a string.
type badName string

func (badName) MarshalJSON() ([]byte, error) { return []byte("123456789"), nil }

// The SDK's own text about a result can hold what the result holds.
func TestResultThatFitsNoSchema(t *testing.T) {
	cs, log := connect(t, tools.Define(&mcp.Tool{Name: "bad"}, func(context.Context, failInput) (badOutput, error) {
		return badOutput{}, nil
	}))

	res := call(t, cs, "bad", nil)

	assert.True(t, res.IsError)
	assert.Contains(t, text(t, res), `"kind":"internal"`)
	assert.NotContains(t, text(t, res), "123456789")
	assert.Contains(t, log.String(), `level=ERROR msg="the SDK couldn't encode a result" tool=bad`)
	assert.Contains(t, log.String(), "outcome=internal")
	assert.NotContains(t, log.String(), "123456789")
}

func TestResultsFitTheirSchema(t *testing.T) {
	d, err := territory.Load()
	require.NoError(t, err)
	cs, _ := connect(t, tools.ValidateID(), tools.FindTerritory(d))
	listed, err := cs.ListTools(t.Context(), nil)
	require.NoError(t, err)

	calls := map[string][]map[string]any{
		"validate_id": {{"id": "0102340567"}, {"id": "123"}},
		// A district created by a later law has the date of the law.
		"find_territory": {{"query": "Barva"}, {"query": "Puerto Jiménez"}, {}},
	}
	require.Len(t, listed.Tools, len(calls))
	for _, tool := range listed.Tools {
		raw, err := json.Marshal(tool.OutputSchema)
		require.NoError(t, err)
		var schema jsonschema.Schema
		require.NoError(t, json.Unmarshal(raw, &schema))
		resolved, err := schema.Resolve(nil)
		require.NoError(t, err)

		require.NotEmpty(t, calls[tool.Name], tool.Name)
		for _, args := range calls[tool.Name] {
			res := call(t, cs, tool.Name, args)
			assert.NoError(t, resolved.Validate(structured(t, res)), "%s %v", tool.Name, args)
		}
	}
}
