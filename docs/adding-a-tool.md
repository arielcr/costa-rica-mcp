# Adding a tool

This guide adds a small tool from start to end: `get_id_type`, which says what one of Hacienda's ID type codes stands for. An electronic invoice carries the code, such as `02`, and a reader wants the name. It needs no source, so it shows the whole path of a tool with nothing else in the way. The last part covers a tool that asks a source.

The tool is an example and isn't part of the server.

Before you start, two things to decide, as for any tool:

- **Is it a question someone asks?** A tool the model can't tell from another one makes it choose badly.
- **Where does the answer come from?** Every successful result names its source.

## 1. Write the failing test

A test of a tool calls it through a real server, over an in-memory transport. `connect`, `call`, `structured` and `text` are helpers in `tool_test.go`.

Create `internal/tools/get_id_type_test.go`:

```go
package tools_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/arielcr/costa-rica-mcp/internal/tools"
)

func TestGetIDType(t *testing.T) {
	tests := map[string]struct {
		code string
		want []any // type and name, or nil for an error
	}{
		"cédula física":   {code: "01", want: []any{"fisica", "Cédula física"}},
		"cédula jurídica": {code: "02", want: []any{"juridica", "Cédula jurídica"}},
		"DIMEX":           {code: "03", want: []any{"dimex", "DIMEX"}},
		"NITE":            {code: "04", want: []any{"nite", "NITE"}},
		"unknown code":    {code: "09"},
		"without the 0":   {code: "1"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cs, _ := connect(t, tools.GetIDType())

			res := call(t, cs, "get_id_type", map[string]any{"code": tt.code})

			if tt.want == nil {
				assert.True(t, res.IsError)
				assert.JSONEq(t, `{"kind":"invalid_input",
					"message":"Hacienda's ID type codes are 01, 02, 03 and 04"}`, text(t, res))
				return
			}
			got := structured(t, res)
			assert.Equal(t, tt.want, []any{got["type"], got["name"]})
			assert.Equal(t, tt.code, got["code"])
			assert.Contains(t, got["source"], "url")
		})
	}
}
```

Run it and see it fail, because `tools.GetIDType` doesn't exist:

```sh
go test ./internal/tools
```

## 2. Write the tool

One file holds the input, the result, the definition and the handler.

Create `internal/tools/get_id_type.go`:

```go
package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

type getIDTypeInput struct {
	Code string `json:"code" jsonschema:"Hacienda's code of an ID type, two digits, such as 02"`
}

type getIDTypeResult struct {
	idTypeInfo
	Source domain.Source `json:"source"`
}

// GetIDType is the get_id_type tool.
func GetIDType() Tool {
	return define(&mcp.Tool{
		Name:  "get_id_type",
		Title: "Get a Costa Rican ID type by its code",
		Description: "Says which type of ID one of Hacienda's codes stands for, such as the code of the " +
			"issuer or the receiver in an electronic invoice (factura electrónica): " +
			"cédula física, cédula jurídica, DIMEX or NITE. It works offline. " +
			"It takes the code of a type, not an ID number.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: new(false)},
	}, func(_ context.Context, in getIDTypeInput) (getIDTypeResult, error) {
		t := domain.IDTypeOf(in.Code)
		if t == "" {
			return getIDTypeResult{}, invalidInput("Hacienda's ID type codes are 01, 02, 03 and 04")
		}
		return getIDTypeResult{
			idTypeInfo: idTypeInfo{Type: t, Code: t.Code(), Name: t.Name()},
			Source:     idSource(),
		}, nil
	})
}
```

```sh
go test ./internal/tools
```

What the pieces do:

- `define`, in `tool.go`, builds the input and output schemas from the two Go types, marks the tool as read-only and turns an error into a result that the model can act on. A `domain.Error` goes out with its kind and message. Any other error is a bug: it goes to the log and the client learns only that there is one.
- The `jsonschema` tags are what the model reads about each field. State the format, and say what a field is not for.
- A field is required unless its `json` tag has `omitempty`.
- The description is how the model chooses. It is in English, with the Spanish words people use, so that a question in Spanish finds the tool.
- A type that reflection would describe wrongly, or a fixed list, gets an entry in `typeSchemas`, in `schema.go`.
- `OpenWorldHint: new(false)` says that the tool asks nothing outside the server.
- `idTypeInfo` and `idSource` come from `validate_id.go`. A tool with a source of its own writes its own `domain.Source`, with the day it was last checked.
- An error message doesn't repeat the input. It could be an ID.

## 3. Register it

This is the only line of the server that changes. In `internal/cli/wire.go`, add the tool to the list in `newServer`:

```go
		tools.GetIDType(),
```

Now run everything:

```sh
go test ./...
```

## 4. What breaks, and why it should

The tests of `internal/cli` run against the server as it is wired, so a new tool can't go unnoticed. Three of them fail.

**`TestResultsFitTheirSchema`** wants a sample call for every tool, and checks its result against the output schema. In `internal/cli/wire_test.go`, add it to `samples`:

```go
		"get_id_type": {{"code": "02"}},
```

**`TestToolDefinitions`** compares the tools' names, descriptions and schemas with a golden file. Rewrite it, and then read the diff of `internal/cli/testdata/tools.golden.json` as a reviewer would:

```sh
go test ./internal/cli -update
```

**`TestASessionWithTheRemoteServer`** counts the tools of the remote server. In `internal/cli/serve_test.go`, raise the number:

```go
	assert.Len(t, listed.Tools, 8)
```

Then check everything:

```sh
make lint test
```

Two more places name every tool, and `make lint test` doesn't check them:

- `scripts/image-check.sh` expects the exact list of names from the Docker image. CI runs it, on pull requests and on `main`, so CI fails without the new name. `make image && scripts/image-check.sh` checks it on your computer.
- `README.md` and `README.es.md` have the table of tools, and near the top a list with the same questions. Also, `docs/deployment.md` shows the list that a new deployment answers.

Add a line to `CHANGELOG.md` too. Before you send it, try the tool in a real MCP client and ask a question in your own words. A description that misleads the model doesn't show in any test.

## A tool that asks a source

`get_cabys` is a good one to read, from the top down.

**The tool declares what it needs.** `CabysCatalog`, in [`internal/tools/search_cabys.go`](../internal/tools/search_cabys.go), is an interface with the two methods that the CABYS tools call. [`get_cabys.go`](../internal/tools/get_cabys.go) checks the input, calls the interface and builds the result. Its test passes a fake. `tools` never imports an adapter, and the linter checks it. The types that cross the interface live in [`internal/domain`](../internal/domain/cabys.go).

**The adapter reads the source.** `CabysItem`, in [`internal/adapter/hacienda/cabys.go`](../internal/adapter/hacienda/cabys.go), only builds the path and reads the answer. The timeouts, the retry, the rate limit and the pauses belong to [`internal/upstream`](../internal/upstream/client.go), so no adapter makes a request of its own. Give the call a name of its own, such as `cabys-code`: pauses and logs go by that name. An answer that lacks something, or has something unexpected, is an error and never a zero value. Test it with an `httptest` server that replays a recorded answer from `testdata`, and write in the `README.md` there where each file comes from. Use public institutions only.

**The cache keeps the answer.** [`internal/cache/lookups.go`](../internal/cache/lookups.go) has a type with the same method, which asks the adapter once. Decide how long an answer is kept and whether "there is none" is kept too. A `Store` never keeps an error. The values are shared, so nothing may write to them.

**`cli` wires them.** In [`wire.go`](../internal/cli/wire.go), the adapter goes into the cache and the cache into the tool:

```go
cabys := cache.NewCabys(source.SearchCabys, source.CabysItem, log)
```

The adapter has the same methods as the cache, so the compiler doesn't notice if the tool gets the adapter. `TestRepeatedCallsAskHaciendaOnce`, in `internal/cli/wire_test.go`, does: add your tool to it. The same file has `fixtures`, which answers the requests of the other wiring tests, so add your path there. No test reaches the network.

**One call to the real API**, behind the `integration` build tag, in the adapter's `integration_test.go`. It makes one request, and it isn't run on a push.

Nothing that reaches the log may hold a parameter, a result, an ID or a name.
