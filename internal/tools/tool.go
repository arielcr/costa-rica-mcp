// Package tools holds the tools of the MCP server, one per file.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// Tool registers one tool in a server. Failures that the client isn't told
// about go to log.
type Tool func(s *mcp.Server, log *slog.Logger)

// define makes a tool from its definition and a typed handler. The schemas come
// from In and Out, and an error of the handler becomes the result. With a
// *failedResult the result is the handler's own, marked as an error.
func define[In, Out any](def *mcp.Tool, h func(context.Context, In) (Out, error)) Tool {
	return defineLogging(def, func(*slog.Logger) func(context.Context, In) (Out, error) { return h })
}

// defineLogging is define for a handler that writes to the log itself. The log
// is known only when the tool is registered.
func defineLogging[In, Out any](def *mcp.Tool, handler func(*slog.Logger) func(context.Context, In) (Out, error)) Tool {
	def.InputSchema = schemaFor[In]()
	def.OutputSchema = schemaFor[Out]()
	if def.Annotations == nil {
		def.Annotations = &mcp.ToolAnnotations{}
	}
	def.Annotations.ReadOnlyHint = true // nothing here changes anything

	return func(s *mcp.Server, log *slog.Logger) {
		h := handler(log)
		mcp.AddTool(s, def, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := h(ctx, in)
			if err == nil {
				return nil, out, nil
			}
			var failed *failedResult
			if errors.As(err, &failed) {
				return keptResult(out, failed.cause), out, nil
			}
			var zero Out
			return ErrorResult(reportable(ctx, log, def.Name, err)), zero, nil
		})
	}
}

// failedResult is the error of a handler whose result says by itself what
// failed, so the client gets it whole. cause is what the log is told.
type failedResult struct{ cause *domain.Error }

func (f *failedResult) Error() string { return f.cause.Message }

// keptResult has to write the result itself: the SDK writes none for an error.
func keptResult(out any, cause *domain.Error) *mcp.CallToolResult {
	body := marshal(out)
	res := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(body)}},
		StructuredContent: json.RawMessage(body),
	}
	res.SetError(cause)
	return res
}

// reportable is what the client is told about err. A bug goes to the log, and
// the client learns only that there is one.
func reportable(ctx context.Context, log *slog.Logger, tool string, err error) *domain.Error {
	e := asDomainError(ctx, err)
	if e.Kind == domain.KindInternal {
		logBug(ctx, log, tool, err)
		return InternalError()
	}
	return e
}

func logBug(ctx context.Context, log *slog.Logger, tool string, err error) {
	log.ErrorContext(ctx, "internal error", "tool", tool, "error", err)
}

func asDomainError(ctx context.Context, err error) *domain.Error {
	var e *domain.Error
	switch {
	case errors.As(err, &e):
		return e
	// The time of the call ran out, which only waiting for a source can do. A
	// canceled call ends here too: its result reaches nobody, and the server
	// logs it as canceled.
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return &domain.Error{Kind: domain.KindSourceUnavailable, Message: "the source didn't answer in time. Try again later"}
	}
	return InternalError()
}

// checkDateArguments accepts one day as date, a range as from and to, or none.
func checkDateArguments(date, from, to *string) error {
	switch {
	case date != nil && (from != nil || to != nil):
		return invalidInput("use date for one day, or from and to for a range, not both")
	case (from == nil) != (to == nil):
		return invalidInput("a range needs both from and to. For one day, use date")
	}
	return nil
}

// invalidInput is the failure of an input that a tool itself rejects.
func invalidInput(message string) *domain.Error {
	return &domain.Error{Kind: domain.KindInvalidInput, Message: message}
}

// InternalError is all that a client learns about a bug.
func InternalError() *domain.Error {
	return &domain.Error{
		Kind:    domain.KindInternal,
		Message: "something failed inside this server. It is a bug, so please report it",
	}
}

// errorBody is a failure as the model reads it, of a whole call or of one item
// of a batch.
type errorBody struct {
	Kind    domain.ErrorKind `json:"kind"`
	Message string           `json:"message"`
	Source  string           `json:"source,omitempty"`
	// Rounded up, so that a retry after it isn't too early.
	RetryAfter int64 `json:"retry_after_seconds,omitempty"`
}

func newErrorBody(e *domain.Error) errorBody {
	return errorBody{e.Kind, e.Message, e.Source, int64((e.RetryAfter + time.Second - 1) / time.Second)}
}

// ErrorResult makes the result of a failed call: JSON that the model can act
// on. The result keeps e, so that the server can log its kind.
func ErrorResult(e *domain.Error) *mcp.CallToolResult {
	res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(marshal(newErrorBody(e)))}}}
	res.SetError(e)
	return res
}

// marshal writes a result of this package's own types, which can't fail.
func marshal(v any) []byte {
	body, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("marshal a tool result: %v", err))
	}
	return body
}
