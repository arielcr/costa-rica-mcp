package hacienda_test

import (
	"bytes"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

// reply is one answer of the fake Hacienda.
type reply struct {
	status int
	body   string
}

func ok(body string) reply { return reply{http.StatusOK, body} }

// fake is a Client in front of a test server.
type fake struct {
	*hacienda.Client
	log *bytes.Buffer

	mu       sync.Mutex
	requests []string // as they arrived: path and encoded query
}

func (f *fake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// serve answers every request with what answer says for its path and query.
func serve(t *testing.T, answer func(uri string) reply) *fake {
	t.Helper()
	f := &fake{log: &bytes.Buffer{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.URL.RequestURI())
		f.mu.Unlock()
		a := answer(r.URL.RequestURI())
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(server.Close)
	f.Client = hacienda.New(upstream.New(config(server.URL, f.log, nil)))
	return f
}

// config has a limit that no test notices.
func config(baseURL string, log io.Writer, transport http.RoundTripper) upstream.Config {
	return upstream.Config{
		Source:    domain.Hacienda,
		BaseURL:   baseURL,
		PerSecond: 1000,
		Burst:     1000,
		Transport: transport,
		Log:       slog.New(slog.NewTextHandler(log, nil)),
		Hint:      hacienda.Hint,
	}
}

// always gives the same answer to every request.
func always(t *testing.T, r reply) *fake {
	t.Helper()
	return serve(t, func(string) reply { return r })
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	require.NoError(t, err)
	return string(b)
}

// replay answers with the recorded responses. Any other request is a 500, so a
// wrong URL fails the test.
func replay(t *testing.T) *fake {
	t.Helper()
	recorded := map[string]reply{
		"/fe/ae?identificacion=4000004017":                          ok(fixture(t, "taxpayer.json")),
		"/fe/ae?identificacion=3101999999":                          {http.StatusNotFound, fixture(t, "taxpayer-not-found.json")},
		"/fe/cabys?q=desarrollo+web&top=25":                         ok(fixture(t, "cabys-search.json")),
		"/fe/cabys?q=zzzqqq&top=25":                                 ok(fixture(t, "cabys-search-empty.json")),
		"/fe/cabys?codigo=8314100000200":                            ok(fixture(t, "cabys-code.json")),
		"/fe/cabys?codigo=9999999999999":                            ok(fixture(t, "cabys-code-unknown.json")),
		"/indicadores/tc/dolar":                                     ok(fixture(t, "rate-dolar.json")),
		"/indicadores/tc/dolar/historico?d=2026-03-14&h=2026-03-18": ok(fixture(t, "rate-history.synthetic.json")),
	}
	return serve(t, func(uri string) reply {
		if r, found := recorded[uri]; found {
			return r
		}
		return reply{status: http.StatusInternalServerError}
	})
}

// assertFailure checks what a tool gets from a failed call, and that the
// adapter lets no StatusError out.
func assertFailure(t *testing.T, err error, kind domain.ErrorKind, message string) {
	t.Helper()
	var e *domain.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, kind, e.Kind)
	assert.Equal(t, domain.Hacienda, e.Source)
	assert.Contains(t, e.Message, message)
	var status *upstream.StatusError
	assert.NotErrorAs(t, err, &status)
}

// assertSource checks the source of an answer made between before and now.
func assertSource(t *testing.T, got domain.Source, reference string, before time.Time) {
	t.Helper()
	assert.WithinRange(t, got.RetrievedAt, before, time.Now())
	got.RetrievedAt = time.Time{}
	assert.Equal(t, domain.Source{
		Name:      "Ministerio de Hacienda",
		Reference: reference,
		URL:       "https://api.hacienda.go.cr/docs/",
		AsOfNote:  "The source doesn't publish a date",
	}, got)
}

func TestHint(t *testing.T) {
	tests := []struct {
		op     string
		status int
		want   string
	}{
		{"cabys-search", http.StatusForbidden, "In a search, simpler words may work"},
		{"cabys-search", http.StatusInternalServerError, ""},
		{"cabys-search", 0, ""}, // a pause
		{"cabys-code", http.StatusForbidden, ""},
		{"taxpayer", http.StatusForbidden, ""},
		{"rate-today", http.StatusForbidden, ""},
		{"rate-history", http.StatusForbidden, ""},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, hacienda.Hint(tt.op, tt.status), "%s %d", tt.op, tt.status)
	}
}
