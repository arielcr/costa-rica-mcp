package hacienda_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func march(day int) domain.Date { return domain.Date{Year: 2026, Month: time.March, Day: day} }

// assertRate checks a rate as text, so that it is never a float.
func assertRate(t *testing.T, got domain.Rate, value, date string) {
	t.Helper()
	assert.Equal(t, value, got.Value.String())
	assert.Equal(t, date, got.Date.String())
}

// assertRateSource checks the source of a quote made between before and now,
// whose two rates are of the date asOf.
func assertRateSource(t *testing.T, got domain.Source, asOf string, before time.Time) {
	t.Helper()
	assert.WithinRange(t, got.RetrievedAt, before, time.Now())
	require.NotNil(t, got.AsOf)
	assert.Equal(t, asOf, got.AsOf.String())
	got.RetrievedAt, got.AsOf = time.Time{}, nil
	assert.Equal(t, domain.Source{
		Name:      "Ministerio de Hacienda",
		Reference: "BCCR reference exchange rate, as published by Hacienda",
		URL:       "https://api.hacienda.go.cr/docs/",
	}, got)
}

func TestName(t *testing.T) {
	assert.Equal(t, "Ministerio de Hacienda", replay(t).Name())
}

func TestToday(t *testing.T) {
	before := time.Now()

	got, err := replay(t).Today(context.Background())

	require.NoError(t, err)
	assertRate(t, got.Buy, "444.6", "2026-12-25")
	assertRate(t, got.Sell, "451.81", "2026-12-25")
	assertRateSource(t, got.Source, "2026-12-25", before)
}

// current is an answer for today's rate, with each side as JSON.
func current(buy, sell string) string {
	return `{"compra":` + buy + `,"venta":` + sell + `}`
}

const side = `{"fecha":"2026-03-16","valor":500}`

func TestTodayKeepsTheDateOfEachRate(t *testing.T) {
	body := current(`{"fecha":"2026-03-13","valor":500}`, `{"fecha":"2026-03-16","valor":510}`)

	got, err := always(t, ok(body)).Today(context.Background())

	require.NoError(t, err)
	assertRate(t, got.Buy, "500", "2026-03-13")
	assertRate(t, got.Sell, "510", "2026-03-16")
	assert.Nil(t, got.Source.AsOf)
	assert.Contains(t, got.Source.AsOfNote, "different dates")
}

// Sides of today's rate that must never be shown.
var brokenSides = map[string]string{
	"nothing":      `{}`,
	"a null":       `null`,
	"no rate":      `{"fecha":"2026-03-16"}`,
	"a null rate":  `{"fecha":"2026-03-16","valor":null}`,
	"a rate of 0":  `{"fecha":"2026-03-16","valor":0}`,
	"a negative":   `{"fecha":"2026-03-16","valor":-500}`,
	"a quoted one": `{"fecha":"2026-03-16","valor":"500"}`,
	"an exponent":  `{"fecha":"2026-03-16","valor":5e2}`,
	"a long one":   `{"fecha":"2026-03-16","valor":500.` + strings.Repeat("0", 30) + `}`,
	"no date":      `{"valor":500}`,
	"a bad date":   `{"fecha":"16/03/2026","valor":500}`,
}

const (
	incompleteData = "incomplete or unexpected data"
	unusableAnswer = "didn't give a usable answer"
	historyDown    = "'s exchange rate history isn't available right now"
)

func TestTodayFailures(t *testing.T) {
	type failure struct {
		reply   reply
		message string
	}
	tests := map[string]failure{
		"an empty object":      {ok(`{}`), incompleteData},
		"null":                 {ok(`null`), incompleteData},
		"no sell rate":         {ok(`{"compra":` + side + `}`), incompleteData},
		"no buy rate":          {ok(`{"venta":` + side + `}`), incompleteData},
		"an envelope in a 200": {ok(`{"code":503,"status":"Service unavailable"}`), unusableAnswer},
		"a page in a 200":      {ok("<html></html>"), unusableAnswer},
		"a JSON 404":           {reply{404, `{"error":"Not found"}`}, "unexpected status (404)"},
		"a server error":       {reply{status: 500}, "unexpected status (500)"},
	}
	for name, broken := range brokenSides {
		tests["buy with "+name] = failure{ok(current(broken, side)), incompleteData}
		tests["sell with "+name] = failure{ok(current(side, broken)), incompleteData}
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := always(t, tt.reply).Today(context.Background())

			assert.Zero(t, got)
			assertFailure(t, err, domain.KindSourceUnavailable, tt.message)
		})
	}
}

func TestHistory(t *testing.T) {
	f := replay(t)
	before := time.Now()

	got, err := f.History(context.Background(), march(14), march(18))

	require.NoError(t, err)
	assert.Equal(t, []string{"/indicadores/tc/dolar/historico?d=2026-03-14&h=2026-03-18"}, f.seen())
	require.Len(t, got, 5)
	for i, want := range []struct{ date, buy, sell string }{
		{"2026-03-14", "500", "510"},
		{"2026-03-15", "500", "510"},
		{"2026-03-16", "501", "511"},
		{"2026-03-17", "502", "512"},
		{"2026-03-18", "503", "513"},
	} {
		assertRate(t, got[i].Buy, want.buy, want.date)
		assertRate(t, got[i].Sell, want.sell, want.date)
		assertRateSource(t, got[i].Source, want.date, before)
	}
}

// day is an entry of the history.
func day(date, buy, sell string) string {
	return `{"fecha":"` + date + `","compra":` + buy + `,"venta":` + sell + `}`
}

func TestHistoryReadsBothFormsOfADateAndSorts(t *testing.T) {
	body := "[" + day("2026-03-17", "502", "512") + "," + day("2026-03-16 00:00:00", "501", "511") + "]"

	got, err := always(t, ok(body)).History(context.Background(), march(14), march(18))

	require.NoError(t, err)
	require.Len(t, got, 2)
	assertRate(t, got[0].Sell, "511", "2026-03-16")
	assertRate(t, got[1].Sell, "512", "2026-03-17")
}

func TestHistoryWithoutRates(t *testing.T) {
	got, err := always(t, ok(`[]`)).History(context.Background(), march(14), march(18))

	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestHistoryFailures(t *testing.T) {
	good := day("2026-03-16", "501", "511")
	list := func(entries ...string) reply { return ok("[" + strings.Join(entries, ",") + "]") }
	tests := map[string]struct {
		reply   reply
		message string
	}{
		"null":                 {ok(`null`), incompleteData},
		"a null entry":         {list(good, "null"), incompleteData},
		"an empty entry":       {list(good, `{}`), incompleteData},
		"no buy rate":          {list(`{"fecha":"2026-03-16","venta":511}`), incompleteData},
		"no sell rate":         {list(`{"fecha":"2026-03-16","compra":501}`), incompleteData},
		"a rate of 0":          {list(day("2026-03-16", "0", "511")), incompleteData},
		"a negative rate":      {list(day("2026-03-16", "501", "-511")), incompleteData},
		"a quoted rate":        {list(day("2026-03-16", `"501"`, "511")), incompleteData},
		"no date":              {list(`{"compra":501,"venta":511}`), incompleteData},
		"a time of day":        {list(day("2026-03-16 18:00:00", "501", "511")), incompleteData},
		"midnight with a T":    {list(day("2026-03-16T00:00:00", "501", "511")), incompleteData},
		"midnight with a zone": {list(day("2026-03-16 00:00:00Z", "501", "511")), incompleteData},
		"a day not asked for":  {list(good, day("2026-03-19", "501", "511")), incompleteData},
		"two rates for a day":  {list(good, day("2026-03-16", "501", "512")), incompleteData},
		"an object":            {ok(`{}`), historyDown},
		"an envelope in a 200": {ok(`{"code":503,"status":"Service unavailable"}`), historyDown},
		"the endpoint is down": {reply{status: 503}, historyDown},
		"a JSON 404":           {reply{404, `{"error":"Not found"}`}, historyDown},
		"a server error":       {reply{status: 500}, historyDown},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := always(t, tt.reply).History(context.Background(), march(14), march(18))

			assert.Nil(t, got)
			assertFailure(t, err, domain.KindSourceUnavailable, tt.message)
		})
	}
}

// A model reads "try again" as an invitation, and each repeat of this request
// costs Hacienda two that fail. The message doesn't blame the date either.
func TestAFailedHistoryDoesntInviteToRepeatIt(t *testing.T) {
	tests := map[string]struct {
		reply reply
		calls int
	}{
		"down":    {reply{status: 503}, 1},
		"paused":  {reply{status: 503}, 4},
		"refused": {reply{status: 403}, 1},
		"moved":   {reply{status: 404}, 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := always(t, tt.reply)
			var err error
			for range tt.calls {
				_, err = f.History(context.Background(), march(16), march(16))
			}

			assertFailure(t, err, domain.KindSourceUnavailable, historyDown)
			assert.ErrorContains(t, err, "this doesn't mean that the date has no rate")
			assert.ErrorContains(t, err, "Asking again soon, or for the same date another way, such as a range, would most likely fail too")
			assert.NotContains(t, strings.ToLower(err.Error()), "try again")
			var e *domain.Error
			require.ErrorAs(t, err, &e)
			assert.Zero(t, e.RetryAfter)
		})
	}
}

// A caller that gives up says nothing about the source.
func TestHistoryOfACallerThatGaveUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := always(t, ok(`[]`)).History(ctx, march(14), march(18))

	assert.ErrorIs(t, err, context.Canceled)
}

// Today's rate and the history fail apart, so each has its own pauses.
func TestRateOperations(t *testing.T) {
	f := always(t, reply{status: 500})

	_, _ = f.Today(context.Background())
	_, _ = f.History(context.Background(), march(14), march(18))

	assert.Contains(t, f.log.String(), "op=rate-today")
	assert.Contains(t, f.log.String(), "op=rate-history")
}
