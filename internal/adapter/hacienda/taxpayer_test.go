package hacienda_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/adapter/hacienda"
	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

const (
	bccr    = "4000004017"
	unknown = "3101999999"
)

func TestTaxpayer(t *testing.T) {
	f := replay(t)
	before := time.Now()

	got, err := f.Taxpayer(context.Background(), bccr)

	require.NoError(t, err)
	assertSource(t, got.Source, "Taxpayer registration, tax status and economic activities", before)
	got.Source = domain.Source{}
	assert.Equal(t, domain.Taxpayer{
		ID:         bccr,
		Name:       "BANCO CENTRAL DE COSTA RICA",
		IDType:     domain.IDJuridica,
		Regime:     "Régimen general",
		Status:     "Inscrito",
		TaxOffice:  "Dirección de Grandes Contribuyentes Nacionales",
		Delinquent: new(false),
		NonFiler:   new(false),
		Activities: []domain.Activity{{Code: "6411.0", Description: "Banca central", Active: new(true), Primary: new(true)}},
	}, got)
}

// record is a made up answer about nobody.
func record(idType, moroso, omiso, activity string) string {
	return fmt.Sprintf(`{"nombre":"EXAMPLE","tipoIdentificacion":%q,
		"situacion":{"moroso":%q,"omiso":%q,"estado":"Inscrito"},"actividades":[%s]}`,
		idType, moroso, omiso, activity)
}

func TestTaxpayerReadsFlagsAndCodes(t *testing.T) {
	tests := []struct {
		name string
		body string
		want domain.Taxpayer
	}{
		{
			name: "yes",
			body: record("01", "SI", "SI", ""),
			want: domain.Taxpayer{IDType: domain.IDFisica, Delinquent: new(true), NonFiler: new(true)},
		},
		{
			name: "neither yes nor no is unknown, not no",
			body: record("04", "", "N/D", ""),
			want: domain.Taxpayer{IDType: domain.IDNITE},
		},
		{
			name: "an unknown type code leaves the type empty",
			body: record("99", "NO", "NO", ""),
			want: domain.Taxpayer{Delinquent: new(false), NonFiler: new(false)},
		},
		{
			name: "an inactive secondary activity",
			body: record("03", "NO", "NO", `{"estado":"I","tipo":"S","codigo":"1.0","descripcion":"x"}`),
			want: domain.Taxpayer{
				IDType: domain.IDDIMEX, Delinquent: new(false), NonFiler: new(false),
				Activities: []domain.Activity{{Code: "1.0", Description: "x", Active: new(false), Primary: new(false)}},
			},
		},
		{
			name: "an unknown state or kind of activity is unknown, not no",
			body: record("02", "NO", "NO", `{"estado":"X","tipo":"a","codigo":"1.0"}`),
			want: domain.Taxpayer{
				IDType: domain.IDJuridica, Delinquent: new(false), NonFiler: new(false),
				Activities: []domain.Activity{{Code: "1.0"}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := always(t, ok(tt.body)).Taxpayer(context.Background(), bccr)

			require.NoError(t, err)
			assert.Equal(t, tt.want.IDType, got.IDType)
			assert.Equal(t, tt.want.Delinquent, got.Delinquent)
			assert.Equal(t, tt.want.NonFiler, got.NonFiler)
			assert.ElementsMatch(t, tt.want.Activities, got.Activities)
		})
	}
}

func TestTaxpayerFailures(t *testing.T) {
	const (
		notFound   = "Hacienda has no taxpayer with that ID. That doesn't mean that the ID or the person doesn't exist"
		status     = "unexpected status"
		incomplete = "incomplete or unexpected data, so none of it is shown. Trying again may not help. " +
			"The data can be checked with Hacienda"
		unusable = "didn't give a usable answer"
	)
	unavailable := domain.KindSourceUnavailable
	tests := []struct {
		name    string
		reply   reply
		kind    domain.ErrorKind
		message string
	}{
		{"Hacienda's 404", reply{404, fixture(t, "taxpayer-not-found.json")}, domain.KindNotFound, notFound},
		{"a gateway's 404", reply{404, fixture(t, "gateway-not-found.synthetic.html")}, unavailable, status + " (404)"},
		{"another JSON 404", reply{404, `{"error":"No route"}`}, unavailable, status + " (404)"},
		{"an empty 404", reply{status: 404}, unavailable, status + " (404)"},
		{"bad request", reply{400, `{"code":400,"status":"Bad Request"}`}, unavailable, status + " (400)"},
		{"server error", reply{500, `{"error":"Not found"}`}, unavailable, status + " (500)"},
		{"the firewall", reply{403, fixture(t, "forbidden.synthetic.html")}, unavailable, "refused this request"},
		{"an envelope in a 200", ok(`{"code":503,"status":"Service unavailable"}`), unavailable, unusable},
		{"a page in a 200", ok("<html></html>"), unavailable, unusable},
		{"null", ok("null"), unavailable, incomplete},
		{"no name", ok(`{"tipoIdentificacion":"02","situacion":{"estado":"Inscrito"},"actividades":[]}`), unavailable, incomplete},
		{"no ID type", ok(`{"nombre":"EXAMPLE","situacion":{"estado":"Inscrito"},"actividades":[]}`), unavailable, incomplete},
		{"no situation", ok(`{"nombre":"EXAMPLE","tipoIdentificacion":"02","actividades":[]}`), unavailable, incomplete},
		{"no activities", ok(`{"nombre":"EXAMPLE","tipoIdentificacion":"02","situacion":{"estado":"Inscrito"}}`), unavailable, incomplete},
		{"activity without code", ok(record("02", "NO", "NO", `{"estado":"A","tipo":"P"}`)), unavailable, incomplete},
		{"activity without state", ok(record("02", "NO", "NO", `{"tipo":"P","codigo":"1.0"}`)), unavailable, incomplete},
		{"activity without kind", ok(record("02", "NO", "NO", `{"estado":"A","codigo":"1.0"}`)), unavailable, incomplete},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := always(t, tt.reply)

			got, err := f.Taxpayer(context.Background(), unknown)

			assert.Zero(t, got)
			assertFailure(t, err, tt.kind, tt.message)
			assert.NotContains(t, err.Error(), unknown)
			assert.NotContains(t, f.log.String(), unknown)
		})
	}
}

// The recorded 404 reads as not found over the URL that was recorded.
func TestTaxpayerUnknown(t *testing.T) {
	_, err := replay(t).Taxpayer(context.Background(), unknown)

	assertFailure(t, err, domain.KindNotFound, "no taxpayer")
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNetworkErrorKeepsTheIDToItself(t *testing.T) {
	log := &bytes.Buffer{}
	broken := roundTripper(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial " + r.URL.String() + ": connection refused")
	})
	c := hacienda.New(upstream.New(config("https://api.example.test", log, broken)))

	_, err := c.Taxpayer(context.Background(), bccr)

	assertFailure(t, err, domain.KindSourceUnavailable, "didn't give a usable answer")
	assert.NotContains(t, err.Error(), bccr)
	assert.Contains(t, log.String(), "connection error")
	assert.NotContains(t, log.String(), bccr)
}

func TestCallerThatGivesUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := replay(t).Taxpayer(ctx, bccr)

	assert.ErrorIs(t, err, context.Canceled)
}
