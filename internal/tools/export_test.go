package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Define lets the tests register a tool whose handler fails as they need.
func Define[In, Out any](def *mcp.Tool, h func(context.Context, In) (Out, error)) Tool {
	return define(def, h)
}

// Raw lets the tests see the text that an Amount kept.
func (a Amount) Raw() string {
	return a.raw
}
