package cli

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cache is shared, so an answer that shows when it was fetched tells whoever
// asks that someone else looked up the same ID, and when.
func TestACachedTaxpayerDoesNotShowThatSomeoneAsked(t *testing.T) {
	const id = "4-000-004017"
	synctest.Test(t, func(t *testing.T) {
		requests := 0
		hacienda := fixtures(t)
		counted := roundTripper(func(r *http.Request) (*http.Response, error) {
			requests++
			return hacienda.RoundTrip(r)
		})
		lookUp := func(cs *mcp.ClientSession) *mcp.CallToolResult {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "lookup_taxpayer", Arguments: map[string]any{"id": id}})
			require.NoError(t, err)
			require.False(t, res.IsError)
			return res
		}

		asked, _ := stdio(t, "", counted)
		first := lookUp(asked)
		time.Sleep(5 * time.Hour) // it is kept for 6 at least
		cached := lookUp(asked)
		require.Equal(t, 1, requests, "the second answer comes from the cache")

		neverAsked, _ := stdio(t, "", counted)
		fresh := lookUp(neverAsked)
		require.Equal(t, 2, requests)

		assert.Equal(t, fresh, cached)
		assert.Equal(t, first, cached)
	})
}
