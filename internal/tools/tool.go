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
// from In and Out, and an error of the handler becomes the result.
func define[In, Out any](def *mcp.Tool, h func(context.Context, In) (Out, error)) Tool {
	def.InputSchema = schemaFor[In]()
	def.OutputSchema = schemaFor[Out]()
	if def.Annotations == nil {
		def.Annotations = &mcp.ToolAnnotations{}
	}
	def.Annotations.ReadOnlyHint = true // nothing here changes anything

	return func(s *mcp.Server, log *slog.Logger) {
		mcp.AddTool(s, def, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := h(ctx, in)
			if err == nil {
				return nil, out, nil
			}
			e := asDomainError(ctx, err)
			if e.Kind == domain.KindInternal {
				log.ErrorContext(ctx, "internal error", "tool", def.Name, "error", err)
				e = InternalError()
			}
			var zero Out
			return ErrorResult(e), zero, nil
		})
	}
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

// InternalError is all that a client learns about a bug.
func InternalError() *domain.Error {
	return &domain.Error{
		Kind:    domain.KindInternal,
		Message: "something failed inside this server. It is a bug, so please report it",
	}
}

// ErrorResult makes the result of a failed call: JSON that the model can act
// on. The result keeps e, so that the server can log its kind.
func ErrorResult(e *domain.Error) *mcp.CallToolResult {
	body, err := json.Marshal(struct {
		Kind    domain.ErrorKind `json:"kind"`
		Message string           `json:"message"`
		Source  string           `json:"source,omitempty"`
		// Rounded up, so that a retry after it isn't too early.
		RetryAfter int64 `json:"retry_after_seconds,omitempty"`
	}{e.Kind, e.Message, e.Source, int64((e.RetryAfter + time.Second - 1) / time.Second)})
	if err != nil {
		panic(fmt.Sprintf("marshal a tool error: %v", err)) // only strings and a number
	}
	res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}
	res.SetError(e)
	return res
}
