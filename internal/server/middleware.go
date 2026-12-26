package server

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

// callTimeout bounds everything one tool call does, its requests included.
const callTimeout = 20 * time.Second

// Outcomes of a call that are not the kind of an error.
const (
	invalidArguments = "invalid_arguments" // they didn't match the schema
	unknownTool      = "unknown_tool"
	canceled         = "canceled" // the client gave up on it
)

// observe limits the time of each tool call, contains its panics and logs it.
// Parameters and results are never logged, because they can hold an ID.
func observe(log *slog.Logger) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(ctx, callTimeout)
			defer cancel()

			var name string
			if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && p != nil {
				name = p.Name
			}
			defer func() {
				// The SDK doesn't recover a panic, so one would end the process. Its
				// value is left out of the log: it can hold anything.
				if recover() != nil {
					log.ErrorContext(ctx, "tool panicked", "tool", name, "stack", string(debug.Stack()))
					res, err = tools.ErrorResult(tools.InternalError()), nil
				}

				outcome, source := outcomeOf(res, err)
				switch {
				case outcome == unknownTool:
					// The name is whatever the client sent.
					name = ""
				case err != nil:
					// The SDK couldn't build the result. Its text can quote the
					// result, so it goes neither to the client nor to the log.
					log.ErrorContext(ctx, "the SDK couldn't encode a result", "tool", name)
					res, err = tools.ErrorResult(tools.InternalError()), nil
				}
				// Whatever failed, it failed because nobody was waiting any more.
				// This changes only the label: what was decided above stands.
				if outcome != "ok" && errors.Is(ctx.Err(), context.Canceled) {
					outcome = canceled
				}
				var attrs []any
				if name != "" {
					attrs = append(attrs, "tool", name)
				}
				attrs = append(attrs, "duration", time.Since(start), "outcome", outcome)
				if source != "" {
					attrs = append(attrs, "source", source)
				}
				log.InfoContext(ctx, "tool call", attrs...)
			}()
			return next(ctx, method, req)
		}
	}
}

// outcomeOf is "ok", the kind of the error, invalidArguments or unknownTool.
// source is where a failure came from, a fixed name and never input.
func outcomeOf(res mcp.Result, err error) (outcome, source string) {
	if err != nil {
		var rejected *jsonrpc.Error
		if errors.As(err, &rejected) && rejected.Code == jsonrpc.CodeInvalidParams {
			// Arguments that don't match the schema come back as a result, so
			// this is the SDK not finding the tool.
			return unknownTool, ""
		}
		return string(domain.KindInternal), ""
	}
	result, ok := res.(*mcp.CallToolResult)
	if !ok || !result.IsError {
		return "ok", ""
	}
	var e *domain.Error
	if errors.As(result.GetError(), &e) {
		return string(e.Kind), e.Source
	}
	// Only the SDK makes other errors: the arguments didn't match the schema.
	return invalidArguments, ""
}
