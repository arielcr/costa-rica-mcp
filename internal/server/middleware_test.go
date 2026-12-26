package server

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
)

// The name of a tool that doesn't exist is whatever the client sent, and it
// stays out of the log even when the client has given up on the call.
func TestCanceledCallOfAnUnknownTool(t *testing.T) {
	var log bytes.Buffer
	unknown := &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "unknown tool"}
	handle := observe(slog.New(slog.NewTextHandler(&log, nil)))(
		func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, unknown })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	res, err := handle(ctx, "tools/call", &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Name: "lookup_198760543"},
	})

	assert.Nil(t, res)
	assert.Same(t, unknown, err)
	assert.Contains(t, log.String(), "outcome=canceled")
	assert.NotContains(t, log.String(), "198760543")
	assert.NotContains(t, log.String(), "tool=")
	assert.NotContains(t, log.String(), "level=ERROR")
}
