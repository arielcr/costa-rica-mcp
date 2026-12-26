package bccr_test

import (
	"bytes"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/bccr"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

const token = "test-token"

// reply is one answer of the fake BCCR.
type reply struct {
	status int
	body   string
}

func ok(body string) reply { return reply{http.StatusOK, body} }

// fake is a Client in front of a test server.
type fake struct {
	*bccr.Client
	log *bytes.Buffer

	mu       sync.Mutex
	requests []*http.Request // as they arrived
}

func (f *fake) seen() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// always gives the same answer to every request.
func always(t *testing.T, a reply) *fake {
	t.Helper()
	f := &fake{log: &bytes.Buffer{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r)
		f.mu.Unlock()
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(server.Close)
	f.Client = bccr.New(upstream.New(config(server.URL, f.log, nil)))
	return f
}

// config sends a token as the server does, and has a limit that no test
// notices.
func config(baseURL string, log io.Writer, transport http.RoundTripper) upstream.Config {
	return upstream.Config{
		Source:    domain.BCCR,
		BaseURL:   baseURL,
		PerSecond: 1000,
		Burst:     1000,
		Header:    http.Header{"Authorization": {"Bearer " + token}},
		Transport: transport,
		Log:       slog.New(slog.NewTextHandler(log, nil)),
		Hint:      bccr.Hint,
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	require.NoError(t, err)
	return string(b)
}

// assertFailure checks what a tool gets from a failed call, and that the
// adapter lets no StatusError out and keeps the token to itself.
func assertFailure(t *testing.T, err error, message string) {
	t.Helper()
	var e *domain.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, domain.KindSourceUnavailable, e.Kind)
	assert.Equal(t, domain.BCCR, e.Source)
	assert.Contains(t, e.Message, message)
	assert.NotContains(t, strings.ToLower(e.Message), token)
	var status *upstream.StatusError
	assert.NotErrorAs(t, err, &status)
}

func TestHint(t *testing.T) {
	const renew = "Check BCCR_TOKEN, and create a new token on the BCCR's site if it expired"
	tests := []struct {
		status int
		want   string
	}{
		{http.StatusInternalServerError, renew},
		// It starts no pause: upstream doesn't count it as a failure.
		{http.StatusUnauthorized, ""},
		{http.StatusForbidden, ""},
		{http.StatusServiceUnavailable, ""},
		{http.StatusOK, ""},
		{0, ""},
	}
	for _, op := range []string{"rate-today", "rate-history", "indicator"} {
		for _, tt := range tests {
			assert.Equal(t, tt.want, bccr.Hint(op, tt.status), "%s %d", op, tt.status)
		}
	}
}
