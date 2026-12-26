package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// Define lets the tests register a tool whose handler fails as they need.
func Define[In, Out any](def *mcp.Tool, h func(context.Context, In) (Out, error)) Tool {
	return define(def, h)
}

// Failed lets the tests end a handler with a result that is an error.
func Failed(cause *domain.Error) error {
	return &failedResult{cause}
}

// Raw lets the tests see the text that an Amount kept.
func (a Amount) Raw() string {
	return a.raw
}
