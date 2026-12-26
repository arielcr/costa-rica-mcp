package rates

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	hacienda = domain.Hacienda
	bccr     = domain.BCCR
)

// Today is 2026-10-06 in every test. In UTC it is already the 7th.
func now() time.Time {
	return time.Date(2026, 10, 6, 19, 0, 0, 0, domain.Location()).UTC()
}

// quote makes the rates of a day. Buy is always 455, so that tests only say
// what sell is.
func quote(t *testing.T, source, day, sell string) domain.Quote {
	t.Helper()
	d := date(t, day)
	return domain.NewQuote(
		domain.Rate{Value: decimal.RequireFromString("455"), Date: d},
		domain.Rate{Value: decimal.RequireFromString(sell), Date: d},
		domain.Source{Name: source},
	)
}

// mixed is a quote whose rates have their own dates.
func mixed(t *testing.T, buyDay, sellDay string) domain.Quote {
	t.Helper()
	q := quote(t, hacienda, sellDay, "462.29")
	return domain.NewQuote(domain.Rate{Value: q.Buy.Value, Date: date(t, buyDay)}, q.Sell, q.Source)
}

// fake is a Source that records what it was asked.
type fake struct {
	name       string
	today      domain.Quote
	todayErr   error
	days       []domain.Quote // its history, in order
	historyErr error
	takes      time.Duration
	panics     bool

	mu    sync.Mutex
	asked []string
}

func (f *fake) Name() string { return f.name }

func (f *fake) ask(ctx context.Context, what string) error {
	f.mu.Lock()
	f.asked = append(f.asked, what)
	f.mu.Unlock()
	if f.panics {
		panic("secret 198760543")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(f.takes):
		return nil
	}
}

func (f *fake) Today(ctx context.Context) (domain.Quote, error) {
	if err := f.ask(ctx, "today"); err != nil {
		return domain.Quote{}, err
	}
	return f.today, f.todayErr
}

func (f *fake) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) {
	if err := f.ask(ctx, "history "+from.String()+" "+to.String()); err != nil {
		return nil, err
	}
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return slices.DeleteFunc(slices.Clone(f.days), func(q domain.Quote) bool {
		return q.Sell.Date.Compare(from) < 0 || q.Sell.Date.Compare(to) > 0
	}), nil
}

func (f *fake) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(slices.Values(f.asked))
}

func down(source string, retry time.Duration) error {
	return &domain.Error{Kind: domain.KindSourceUnavailable, Message: source + " didn't answer in time. Try again later", Source: source, RetryAfter: retry}
}

func busy(source string, retry time.Duration) error {
	return &domain.Error{Kind: domain.KindBusy, Message: "too many requests to " + source + " are already waiting", Source: source, RetryAfter: retry}
}

func service(sources ...*fake) *Service {
	var s []Source
	for _, f := range sources {
		s = append(s, f)
	}
	return NewService(now, slog.New(slog.DiscardHandler), s...)
}

func domainError(t *testing.T, err error) *domain.Error {
	t.Helper()
	var e *domain.Error
	require.ErrorAs(t, err, &e)
	return e
}

func TestOn(t *testing.T) {
	q := func(source, day, sell string) domain.Quote { return quote(t, source, day, sell) }
	// The days around Saturday the 3rd, with and without it.
	whole := func(source string) []domain.Quote {
		return []domain.Quote{q(source, "2026-10-02", "462.29"), q(source, "2026-10-03", "462.08"), q(source, "2026-10-05", "462.08")}
	}
	gap := func(source string) []domain.Quote {
		return []domain.Quote{q(source, "2026-10-02", "462.29"), q(source, "2026-10-05", "462.08")}
	}

	type want struct {
		sell, from string
		rateDate   string // the requested one when empty
		note       []string
		kind       domain.ErrorKind
		message    []string
		retry      time.Duration
		source     string // of an error
	}
	const hint = "with a free token in BCCR_TOKEN"

	tests := map[string]struct {
		date    string
		sources []*fake
		want    want
		asked   [][]string // by each source
	}{
		"the 6th, the source has it": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: q(hacienda, "2026-10-06", "461")}, {name: bccr}},
			want:    want{sell: "461", from: hacienda},
			asked:   [][]string{{"today"}, nil},
		},
		"the 7th": {
			date:    "2026-10-07",
			sources: []*fake{{name: hacienda}},
			want:    want{kind: domain.KindInvalidInput, message: []string{"2026-10-07", "after today", "2026-10-06"}},
			asked:   [][]string{nil},
		},
		"1899-12-31": {
			date:    "1899-12-31",
			sources: []*fake{{name: hacienda}},
			want:    want{kind: domain.KindInvalidInput, message: []string{"1900-01-01"}},
			asked:   [][]string{nil},
		},
		"today, not found yet": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")}},
			want: want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{
				"Today's rate (2026-10-06) couldn't be found yet. This is the latest one found, dated 2026-10-05",
			}},
			asked: [][]string{{"today"}},
		},
		"today, the first source is late and the next has it": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.29")},
				{name: bccr, today: q(bccr, "2026-10-06", "462.08")},
			},
			want:  want{sell: "462.08", from: bccr},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, one rate of the first source is old and the next has both": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: mixed(t, "2026-10-05", "2026-10-06")},
				{name: bccr, today: q(bccr, "2026-10-06", "461")},
			},
			want:  want{sell: "461", from: bccr},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, both late, the second is newer": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-02", "462.29")},
				{name: bccr, today: q(bccr, "2026-10-05", "462.08")},
			},
			want:  want{sell: "462.08", from: bccr, rateDate: "2026-10-05", note: []string{"latest one found, dated 2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, both late, the first is newer": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, today: q(bccr, "2026-10-02", "462.29")},
			},
			want:  want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{"2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, both late with one date, the first one's": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, today: q(bccr, "2026-10-05", "999")},
			},
			want:  want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{"2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		// The sell date decides, whatever the buy date says.
		"today, the newer sell rate next to an older buy rate": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-02", "461")},
				{name: bccr, today: mixed(t, "2026-10-01", "2026-10-05")},
			},
			// mixed makes Hacienda's quotes, so its name is the second one's too.
			want: want{sell: "462.29", from: hacienda, rateDate: "2026-10-05", note: []string{
				"dated 2026-10-01", "dated 2026-10-05",
			}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, late and then down": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, todayErr: down(bccr, time.Minute)},
			},
			want: want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{
				"couldn't be found yet", "latest one found, dated 2026-10-05",
			}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, late and then busy": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, todayErr: busy(bccr, time.Second)},
			},
			want:  want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{"2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, late and then too old": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, today: q(bccr, "2026-09-28", "462")},
			},
			want:  want{sell: "462.08", from: hacienda, rateDate: "2026-10-05", note: []string{"2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, down and then late": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, todayErr: down(hacienda, 0)},
				{name: bccr, today: q(bccr, "2026-10-05", "462.08")},
			},
			want:  want{sell: "462.08", from: bccr, rateDate: "2026-10-05", note: []string{"couldn't be found yet", "2026-10-05"}},
			asked: [][]string{{"today"}, {"today"}},
		},
		"a bug stops the chain of today, even with a rate kept": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-05", "462.08")},
				{name: bccr, todayErr: errors.New("boom")},
			},
			want:  want{kind: domain.KindInternal},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, 7 days old": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: q(hacienda, "2026-09-29", "462")}},
			want:    want{sell: "462", from: hacienda, rateDate: "2026-09-29", note: []string{"2026-09-29"}},
			asked:   [][]string{{"today"}},
		},
		"today, 8 days old": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: q(hacienda, "2026-09-28", "462")}},
			want:    want{kind: domain.KindSourceUnavailable, source: hacienda, message: []string{"2026-09-28", "7 days", hint}},
			asked:   [][]string{{"today"}},
		},
		"today, 8 days old, then the next source": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-09-28", "462")},
				{name: bccr, today: q(bccr, "2026-10-06", "461")},
			},
			want:  want{sell: "461", from: bccr},
			asked: [][]string{{"today"}, {"today"}},
		},
		"today, one of the two rates is 8 days old": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-09-28", "2026-10-06")}},
			want:    want{kind: domain.KindSourceUnavailable, source: hacienda, message: []string{"2026-09-28", "7 days"}},
			asked:   [][]string{{"today"}},
		},
		"today, only the buy rate is today's": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-06", "2026-10-05")}},
			want: want{sell: "462.29", from: hacienda, rateDate: "2026-10-05", note: []string{
				"Today's buy and sell rates (2026-10-06) couldn't both be found yet",
				"a buy rate of 455, dated 2026-10-06, and a sell rate of 462.29, dated 2026-10-05",
			}},
			asked: [][]string{{"today"}},
		},
		"today, the sell rate is the old one": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-06", "2026-09-28")}},
			want:    want{kind: domain.KindSourceUnavailable, source: hacienda, message: []string{"2026-09-28", "7 days"}},
			asked:   [][]string{{"today"}},
		},
		"today, the two rates have their own dates": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-05", "2026-10-06")}},
			want: want{sell: "462.29", from: hacienda, note: []string{
				"2026-10-06", "a buy rate of 455, dated 2026-10-05", "a sell rate of 462.29, dated 2026-10-06",
			}},
			asked: [][]string{{"today"}},
		},
		"today, dated tomorrow, history has today's": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-07", "470"), days: []domain.Quote{q(hacienda, "2026-10-06", "461")}},
				{name: bccr},
			},
			want:  want{sell: "461", from: hacienda},
			asked: [][]string{{"history 2026-10-06 2026-10-06", "today"}, nil},
		},
		"today, one of the two rates is tomorrow's": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-07", "2026-10-06"), days: []domain.Quote{q(hacienda, "2026-10-06", "461")}}},
			want:    want{sell: "461", from: hacienda},
			asked:   [][]string{{"history 2026-10-06 2026-10-06", "today"}},
		},
		// Sell is the rate of invoices: a future one isn't used, even next to a
		// buy rate of today.
		"today, only the sell rate is tomorrow's": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-06", "2026-10-07"), days: []domain.Quote{q(hacienda, "2026-10-06", "461")}}},
			want:    want{sell: "461", from: hacienda},
			asked:   [][]string{{"history 2026-10-06 2026-10-06", "today"}},
		},
		"today, dated tomorrow, history fails": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: q(hacienda, "2026-10-07", "470"), historyErr: down(hacienda, 0)},
				{name: bccr, today: q(bccr, "2026-10-06", "461")},
			},
			want:  want{sell: "461", from: bccr},
			asked: [][]string{{"history 2026-10-06 2026-10-06", "today"}, {"today"}},
		},
		"today, dated tomorrow, history has only earlier days": {
			date: "2026-10-06",
			sources: []*fake{{
				name: hacienda, today: q(hacienda, "2026-10-07", "470"),
				days: []domain.Quote{q(hacienda, "2026-10-05", "462.08")},
			}},
			want: want{kind: domain.KindSourceUnavailable, source: hacienda, message: []string{
				"dated after today", "none for 2026-10-06", hint,
			}},
			asked: [][]string{{"history 2026-10-06 2026-10-06", "today"}},
		},
		"no source is asked about a day before 1900": {
			date:    "1900-01-03",
			sources: []*fake{{name: hacienda, days: []domain.Quote{q(hacienda, "1900-01-03", "2")}}},
			want:    want{sell: "2", from: hacienda},
			asked:   [][]string{{"history 1900-01-01 1900-01-10"}},
		},
		"Saturday the 3rd, Hacienda has it": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, days: whole(hacienda)}, {name: bccr, days: whole(bccr)}},
			want:    want{sell: "462.08", from: hacienda},
			asked:   [][]string{{"history 2026-09-26 2026-10-05"}, nil},
		},
		"Saturday the 3rd, only the BCCR has it": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, days: gap(hacienda)}, {name: bccr, days: whole(bccr)}},
			want:    want{sell: "462.08", from: bccr},
			asked:   [][]string{{"history 2026-09-26 2026-10-05"}, {"history 2026-09-26 2026-10-05"}},
		},
		"Saturday the 3rd, missing everywhere": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, days: gap(hacienda)}, {name: bccr, days: gap(bccr)}},
			want: want{kind: domain.KindNotFound, message: []string{
				"2026-10-03", hacienda, bccr,
				"before it: buy 455, sell 462.29, dated 2026-10-02, from " + hacienda,
				"after it: buy 455, sell 462.08, dated 2026-10-05, from " + hacienda,
				"ask for its date",
			}},
			asked: [][]string{{"history 2026-09-26 2026-10-05"}, {"history 2026-09-26 2026-10-05"}},
		},
		"the closest rates are of any source": {
			date: "2026-09-10",
			sources: []*fake{
				{name: hacienda, days: []domain.Quote{q(hacienda, "2026-09-05", "450"), q(hacienda, "2026-09-11", "452")}},
				{name: bccr, days: []domain.Quote{q(bccr, "2026-09-09", "451"), q(bccr, "2026-09-15", "453")}},
			},
			want: want{kind: domain.KindNotFound, message: []string{
				"sell 451, dated 2026-09-09, from " + bccr, "sell 452, dated 2026-09-11, from " + hacienda,
			}},
			asked: [][]string{{"history 2026-09-03 2026-09-17"}, {"history 2026-09-03 2026-09-17"}},
		},
		"missing, with one rate before": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, days: []domain.Quote{q(hacienda, "2026-10-02", "462.29")}}},
			want: want{kind: domain.KindNotFound, source: hacienda, message: []string{
				"before it: buy 455, sell 462.29, dated 2026-10-02", "To use it, ask for its date",
			}},
			asked: [][]string{{"history 2026-09-26 2026-10-05"}},
		},
		"missing, with nothing around": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda}},
			want: want{kind: domain.KindNotFound, source: hacienda, message: []string{
				"2026-10-03",
				"None within 7 days of it came back, so the answer may be incomplete: if other dates were asked too, ask for this one alone",
			}},
			asked: [][]string{{"history 2026-09-26 2026-10-05"}},
		},
		"Hacienda down, the BCCR has it": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: down(hacienda, 0)}, {name: bccr, days: whole(bccr)}},
			want:    want{sell: "462.08", from: bccr},
		},
		"Hacienda down, the BCCR answers without the date": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: down(hacienda, time.Minute)}, {name: bccr, days: gap(bccr)}},
			want: want{kind: domain.KindSourceUnavailable, retry: time.Minute, message: []string{
				"2026-10-03", hacienda + " didn't answer", bccr + " has no rate for that date",
			}},
		},
		"Hacienda busy, the BCCR has it": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: busy(hacienda, time.Second)}, {name: bccr, days: whole(bccr)}},
			want:    want{sell: "462.08", from: bccr},
		},
		"Hacienda busy, no other source": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: busy(hacienda, 7*time.Second)}},
			want:    want{kind: domain.KindBusy, source: hacienda, retry: 7 * time.Second, message: []string{"too many requests"}},
		},
		"both down": {
			date: "2026-10-03",
			sources: []*fake{
				{name: hacienda, historyErr: down(hacienda, time.Minute)},
				{name: bccr, historyErr: down(bccr, 10*time.Second)},
			},
			want: want{kind: domain.KindSourceUnavailable, retry: 10 * time.Second, message: []string{hacienda, bccr}},
		},
		"both busy, today": {
			date: "2026-10-06",
			sources: []*fake{
				{name: hacienda, todayErr: busy(hacienda, 0)},
				{name: bccr, todayErr: busy(bccr, 5*time.Second)},
			},
			want: want{kind: domain.KindSourceUnavailable, retry: 5 * time.Second, message: []string{hacienda, bccr}},
		},
		"Hacienda down, no other source": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: down(hacienda, time.Minute)}},
			want: want{kind: domain.KindSourceUnavailable, source: hacienda, retry: time.Minute, message: []string{
				"Try again later. When it runs on your own computer, this server can also read the " + bccr, hint,
			}},
		},
		"a bug stops the chain": {
			date:    "2026-10-03",
			sources: []*fake{{name: hacienda, historyErr: errors.New("boom")}, {name: bccr, days: whole(bccr)}},
			want:    want{kind: domain.KindInternal},
			asked:   [][]string{{"history 2026-09-26 2026-10-05"}, nil},
		},
		"a bug stops the chain of today": {
			date:    "2026-10-06",
			sources: []*fake{{name: hacienda, todayErr: errors.New("boom")}, {name: bccr}},
			want:    want{kind: domain.KindInternal},
			asked:   [][]string{{"today"}, nil},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := service(tt.sources...)

			got, err := s.On(t.Context(), date(t, tt.date))

			for i, asked := range tt.asked {
				assert.Equal(t, asked, tt.sources[i].requests(), tt.sources[i].name)
			}
			w := tt.want
			if w.kind != "" {
				require.Error(t, err)
				assert.Zero(t, got)
				assert.Equal(t, w.kind, domain.KindOf(err))
				for _, part := range w.message {
					assert.ErrorContains(t, err, part)
				}
				if w.kind != domain.KindInternal {
					e := domainError(t, err)
					assert.Equal(t, w.source, e.Source)
					assert.Equal(t, w.retry, e.RetryAfter)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, date(t, tt.date), got.Requested)
			assert.Equal(t, w.sell, got.Quote.Sell.Value.String())
			assert.Equal(t, w.from, got.Quote.Source.Name)
			rateDate := w.rateDate
			if rateDate == "" {
				rateDate = tt.date
			}
			assert.Equal(t, date(t, rateDate), got.Quote.Sell.Date)
			if len(w.note) == 0 {
				assert.Empty(t, got.Note)
			}
			for _, part := range w.note {
				assert.Contains(t, got.Note, part)
			}
		})
	}
}

// The errors of a source can be shared with other calls, so they stay as they
// are.
func TestTheHintLeavesTheSourcesErrorAlone(t *testing.T) {
	shared := down(hacienda, 0)
	message := shared.Error()

	_, err := service(&fake{name: hacienda, historyErr: shared}).On(t.Context(), date(t, "2026-10-03"))

	require.Error(t, err)
	assert.NotEqual(t, message, err.Error())
	assert.Equal(t, message, shared.Error())
}

func TestNowIsReadOncePerCall(t *testing.T) {
	reads := 0
	clock := func() time.Time {
		reads++
		return now()
	}
	f := &fake{name: hacienda}
	s := NewService(clock, slog.New(slog.DiscardHandler), f)
	f.today = quote(t, hacienda, "2026-10-07", "470")
	d := date(t, "2026-10-06")

	_, _ = s.On(t.Context(), d)
	assert.Equal(t, 1, reads, "On")
	_, _ = s.Range(t.Context(), d, d)
	assert.Equal(t, 2, reads, "Range")
	_, err := s.Convert(t.Context(), []Item{
		item(t, "1", domain.USD, "2026-10-06"), item(t, "1", domain.USD, "2026-10-01"),
	}, domain.CRC, domain.Sell)
	require.NoError(t, err)
	assert.Equal(t, 3, reads, "Convert")
}

func TestOnACallThatEnds(t *testing.T) {
	for name, day := range map[string]string{"history": "2026-10-03", "today": "2026-10-06"} {
		t.Run(name+", out of time", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := &fake{name: hacienda, todayErr: down(hacienda, 0), historyErr: down(hacienda, 0), takes: 14 * time.Second}
				second := &fake{name: bccr, takes: time.Hour}
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()

				_, err := service(first, second).On(ctx, date(t, day))

				e := domainError(t, err)
				assert.Equal(t, domain.KindSourceUnavailable, e.Kind)
				assert.Contains(t, e.Message, hacienda+" and "+bccr)
			})
		})
		t.Run(name+", canceled", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fake{name: hacienda, takes: time.Hour}
				ctx, cancel := context.WithCancel(t.Context())
				time.AfterFunc(time.Second, cancel)

				_, err := service(f).On(ctx, date(t, day))

				assert.Equal(t, context.Canceled, err)
			})
		})
	}
	late := quote(t, hacienda, "2026-10-05", "462.08")
	t.Run("out of time with a late rate kept", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			second := &fake{name: bccr, takes: time.Hour}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()

			got, err := service(&fake{name: hacienda, today: late}, second).On(ctx, date(t, "2026-10-06"))

			require.NoError(t, err)
			assert.Equal(t, late, got.Quote)
			assert.Contains(t, got.Note, "couldn't be found yet")
		})
	})
	t.Run("canceled with a late rate kept", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			second := &fake{name: bccr, takes: time.Hour}
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, cancel)

			_, err := service(&fake{name: hacienda, today: late}, second).On(ctx, date(t, "2026-10-06"))

			assert.Equal(t, context.Canceled, err)
		})
	})
	t.Run("only the first source was tried", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			second := &fake{name: bccr}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()

			_, err := service(&fake{name: hacienda, takes: time.Hour}, second).On(ctx, date(t, "2026-10-03"))

			assert.ErrorContains(t, err, hacienda)
			assert.NotContains(t, err.Error(), bccr)
			assert.Empty(t, second.requests())
		})
	})
}

// Today's rate and the history of a source share its 14 seconds of a call, or a
// slow source would leave none for the next one.
func TestASourceHasItsTimeForAllItIsAsked(t *testing.T) {
	// Hacienda shows tomorrow's rate, so its history is asked too.
	slow := func(takes time.Duration) *fake {
		return &fake{name: hacienda, today: quote(t, hacienda, "2026-10-07", "470"), takes: takes}
	}
	today := date(t, "2026-10-06")
	// The time of a call, as the server gives it.
	call := func(t *testing.T) (context.Context, context.CancelFunc) {
		return context.WithTimeout(t.Context(), 20*time.Second)
	}

	for name, takes := range map[string]time.Duration{"two slow answers": 13 * time.Second, "one too slow": 15 * time.Second} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				second := &fake{name: bccr, today: quote(t, bccr, "2026-10-06", "462.29")}
				ctx, cancel := call(t)
				defer cancel()
				start := time.Now()

				got, err := service(slow(takes), second).On(ctx, today)

				require.NoError(t, err)
				assert.Equal(t, Applied{Requested: today, Quote: second.today}, got)
				assert.Equal(t, 14*time.Second, time.Since(start))
			})
		})
	}
	t.Run("the only source", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := call(t)
			defer cancel()

			_, err := service(slow(13*time.Second)).On(ctx, today)

			e := domainError(t, err)
			assert.Equal(t, domain.KindSourceUnavailable, e.Kind)
			assert.Equal(t, hacienda, e.Source)
			assert.Contains(t, e.Message, hacienda+" didn't answer in time. ")
			assert.Contains(t, e.Message, "BCCR_TOKEN")
		})
	})
	t.Run("the user leaves", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			second := &fake{name: bccr}
			ctx, cancel := call(t)
			defer cancel()
			time.AfterFunc(13500*time.Millisecond, cancel)

			_, err := service(slow(13*time.Second), second).On(ctx, today)

			assert.Equal(t, context.Canceled, err)
			assert.Empty(t, second.requests())
		})
	})
	t.Run("the call ends first", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			second := &fake{name: bccr}
			ctx, cancel := context.WithTimeout(t.Context(), 13500*time.Millisecond)
			defer cancel()

			_, err := service(slow(13*time.Second), second).On(ctx, today)

			assert.ErrorContains(t, err, "this call ran out of time while asking "+hacienda+" for the rate")
			assert.Empty(t, second.requests())
		})
	})
}

func TestRange(t *testing.T) {
	days := func(source string, ds ...string) []domain.Quote {
		var quotes []domain.Quote
		for _, d := range ds {
			quotes = append(quotes, quote(t, source, d, "460"))
		}
		return quotes
	}
	today := quote(t, hacienda, "2026-10-06", "461")
	yesterdays := quote(t, hacienda, "2026-10-05", "462")

	tests := map[string]struct {
		from, to string
		sources  []*fake
		want     []string // day and source of each quote
		kind     domain.ErrorKind
		message  string
		asked    [][]string
	}{
		"93 days": {
			from: "2026-01-01", to: "2026-04-03",
			sources: []*fake{{name: hacienda}},
			kind:    domain.KindInvalidInput, message: "93 days", asked: [][]string{nil},
		},
		"92 days": {
			from: "2026-01-01", to: "2026-04-02",
			sources: []*fake{{name: hacienda, days: days(hacienda, "2026-01-01", "2026-04-02")}},
			want:    []string{"2026-01-01 " + hacienda, "2026-04-02 " + hacienda},
			asked:   [][]string{{"history 2026-01-01 2026-04-02"}},
		},
		"from after to": {
			from: "2026-01-02", to: "2026-01-01",
			sources: []*fake{{name: hacienda}},
			kind:    domain.KindInvalidInput, message: "is after", asked: [][]string{nil},
		},
		"to in the future": {
			from: "2026-10-01", to: "2026-10-07",
			sources: []*fake{{name: hacienda}},
			kind:    domain.KindInvalidInput, message: "after today", asked: [][]string{nil},
		},
		"before 1900": {
			from: "1899-12-31", to: "1900-01-02",
			sources: []*fake{{name: hacienda}},
			kind:    domain.KindInvalidInput, message: "1900-01-01", asked: [][]string{nil},
		},
		"ends today": {
			from: "2026-10-04", to: "2026-10-06",
			sources: []*fake{{name: hacienda, today: today, days: days(hacienda, "2026-10-04", "2026-10-05")}},
			want:    []string{"2026-10-04 " + hacienda, "2026-10-05 " + hacienda, "2026-10-06 " + hacienda},
			asked:   [][]string{{"history 2026-10-04 2026-10-05", "today"}},
		},
		"only today": {
			from: "2026-10-06", to: "2026-10-06",
			sources: []*fake{{name: hacienda, today: today}},
			want:    []string{"2026-10-06 " + hacienda},
			asked:   [][]string{{"today"}},
		},
		"today isn't out yet": {
			from: "2026-10-05", to: "2026-10-06",
			sources: []*fake{{name: hacienda, today: yesterdays, days: days(hacienda, "2026-10-05")}},
			want:    []string{"2026-10-05 " + hacienda},
		},
		"the next source has today's": {
			from: "2026-10-05", to: "2026-10-06",
			sources: []*fake{
				{name: hacienda, today: yesterdays, days: days(hacienda, "2026-10-05")},
				{name: bccr, today: quote(t, bccr, "2026-10-06", "461")},
			},
			want:  []string{"2026-10-05 " + hacienda, "2026-10-06 " + bccr},
			asked: [][]string{{"history 2026-10-05 2026-10-05", "today"}, {"today"}},
		},
		"only one of today's rates is out": {
			from: "2026-10-06", to: "2026-10-06",
			sources: []*fake{{name: hacienda, today: mixed(t, "2026-10-05", "2026-10-06")}},
			want:    []string{},
		},
		"history down": {
			from: "2026-10-04", to: "2026-10-06",
			sources: []*fake{{name: hacienda, today: today, historyErr: down(hacienda, 0)}},
			kind:    domain.KindSourceUnavailable, message: "BCCR_TOKEN",
			asked: [][]string{{"history 2026-10-04 2026-10-05", "today"}},
		},
		"today down": {
			from: "2026-10-05", to: "2026-10-06",
			sources: []*fake{{name: hacienda, todayErr: down(hacienda, 0), days: days(hacienda, "2026-10-05")}},
			kind:    domain.KindSourceUnavailable, message: "didn't answer",
		},
		"gaps are filled by the next source": {
			from: "2026-10-01", to: "2026-10-03",
			sources: []*fake{
				{name: hacienda, days: days(hacienda, "2026-10-02")},
				{name: bccr, days: days(bccr, "2026-10-01", "2026-10-02", "2026-10-03")},
			},
			want:  []string{"2026-10-01 " + bccr, "2026-10-02 " + hacienda, "2026-10-03 " + bccr},
			asked: [][]string{{"history 2026-10-01 2026-10-03"}, {"history 2026-10-01 2026-10-03"}},
		},
		"a gap with the BCCR down": {
			from: "2026-10-01", to: "2026-10-02",
			sources: []*fake{{name: hacienda, days: days(hacienda, "2026-10-02")}, {name: bccr, historyErr: down(bccr, 0)}},
			kind:    domain.KindSourceUnavailable, message: bccr + " didn't answer",
		},
		"a day that no source has is left out": {
			from: "2026-10-01", to: "2026-10-03",
			sources: []*fake{{name: hacienda, days: days(hacienda, "2026-10-01")}, {name: bccr, days: days(bccr, "2026-10-03")}},
			want:    []string{"2026-10-01 " + hacienda, "2026-10-03 " + bccr},
		},
		"no day at all": {
			from: "2026-10-01", to: "2026-10-02",
			sources: []*fake{{name: hacienda}},
			want:    []string{},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := service(tt.sources...).Range(t.Context(), date(t, tt.from), date(t, tt.to))

			for i, asked := range tt.asked {
				assert.Equal(t, asked, tt.sources[i].requests(), tt.sources[i].name)
			}
			if tt.kind != "" {
				assert.Nil(t, got)
				assert.Equal(t, tt.kind, domain.KindOf(err))
				assert.ErrorContains(t, err, tt.message)
				return
			}
			require.NoError(t, err)
			days := []string{}
			for _, q := range got {
				days = append(days, q.Sell.Date.String()+" "+q.Source.Name)
			}
			assert.Equal(t, tt.want, days)
			assert.NotNil(t, got)
		})
	}
}

func TestRangeAsksHistoryAndTodayAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		f := &fake{
			name: hacienda, takes: 13 * time.Second,
			today: quote(t, hacienda, "2026-10-06", "461"),
			days:  []domain.Quote{quote(t, hacienda, "2026-10-05", "462")},
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		got, err := service(f).Range(ctx, date(t, "2026-10-05"), date(t, "2026-10-06"))

		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.Equal(t, 13*time.Second, time.Since(start))
	})
}

func TestRangeContainsAPanic(t *testing.T) {
	f := &fake{name: hacienda, panics: true}

	got, err := service(f).Range(t.Context(), date(t, "2026-10-05"), date(t, "2026-10-06"))

	assert.Nil(t, got)
	assert.Equal(t, domain.KindInternal, domain.KindOf(err))
}

// lookup is Service.lookup of dates that need few enough requests.
func lookup(t *testing.T, s *Service, dates []domain.Date) map[domain.Date]result {
	t.Helper()
	got, err := s.lookup(t.Context(), s.today(), dates)
	require.NoError(t, err)
	return got
}

func TestLookup(t *testing.T) {
	q := func(day string) domain.Quote { return quote(t, hacienda, day, "460") }
	f := &fake{name: hacienda, today: q("2026-10-06"), days: []domain.Quote{q("2025-01-10"), q("2026-10-01")}}
	dates := []domain.Date{}
	for _, d := range []string{"2026-10-06", "2026-10-01", "2025-01-10", "2026-10-02", "2026-10-07", "1899-12-31", "2026-10-01"} {
		dates = append(dates, date(t, d))
	}

	got := lookup(t, service(f), dates)

	require.Len(t, got, 6)
	for _, d := range []string{"2026-10-06", "2026-10-01", "2025-01-10"} {
		r := got[date(t, d)]
		require.NoError(t, r.err, d)
		assert.Equal(t, date(t, d), r.applied.Requested)
		assert.Equal(t, date(t, d), r.applied.Quote.Sell.Date)
	}
	assert.Equal(t, domain.KindNotFound, domain.KindOf(got[date(t, "2026-10-02")].err))
	assert.Equal(t, domain.KindInvalidInput, domain.KindOf(got[date(t, "2026-10-07")].err))
	assert.Equal(t, domain.KindInvalidInput, domain.KindOf(got[date(t, "1899-12-31")].err))
	assert.Equal(t, []string{"history 2025-01-03 2025-01-17", "history 2026-09-24 2026-10-05", "today"}, f.requests())
}

// A source that cuts a long range short must not have a rate from far away
// offered as the closest one.
func TestLookupOffersOnlyRatesNearby(t *testing.T) {
	const none = "None within 7 days of it came back"
	tests := map[string]struct {
		day       string // the only one that the source has
		says, not string
	}{
		"7 days before": {day: "2026-09-13", says: "before it: buy 455, sell 460, dated 2026-09-13", not: none},
		"8 days before": {day: "2026-09-12", says: none, not: "2026-09-12"},
		"7 days after":  {day: "2026-09-27", says: "after it: buy 455, sell 460, dated 2026-09-27", not: none},
		"8 days after":  {day: "2026-09-28", says: none, not: "2026-09-28"},
		"months before": {day: "2026-04-04", says: none, not: "2026-04-04"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := &fake{name: hacienda, days: []domain.Quote{quote(t, hacienda, tt.day, "460")}}
			// The other dates make one range that holds every day above.
			got := lookup(t, service(f), []domain.Date{date(t, "2026-04-01"), date(t, "2026-09-20"), date(t, "2026-09-30")})

			require.Len(t, f.requests(), 1)
			err := got[date(t, "2026-09-20")].err
			assert.Equal(t, domain.KindNotFound, domain.KindOf(err))
			assert.ErrorContains(t, err, tt.says)
			assert.NotContains(t, err.Error(), tt.not)
		})
	}
}

// A date is answered by the window that has its margins, not by an earlier one
// that happens to reach it.
func TestLookupAsksEachDateInItsOwnWindow(t *testing.T) {
	// The first window ends on 2025-12-29, past the date that starts the second.
	// Only the second reaches the 31st.
	f := &fake{name: hacienda, days: []domain.Quote{quote(t, hacienda, "2025-12-31", "460")}}
	dates := []domain.Date{date(t, "2025-01-10"), date(t, "2025-12-17"), date(t, "2025-12-28")}

	got := lookup(t, service(f), append(dates, date(t, "2025-12-22")))

	assert.Equal(t, []string{"history 2025-01-03 2025-12-29", "history 2025-12-21 2026-01-04"}, f.requests())
	assert.Len(t, got, 4)
	assert.ErrorContains(t, got[date(t, "2025-12-28")].err, "after it: buy 455, sell 460, dated 2025-12-31")
}

func TestLookupAsksAllAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		f := &fake{name: hacienda, takes: time.Second, today: quote(t, hacienda, "2026-10-06", "461")}
		var dates []domain.Date
		for _, d := range []string{"2020-01-01", "2022-01-01", "2024-01-01", "2026-10-06"} {
			dates = append(dates, date(t, d))
		}

		got := lookup(t, service(f), dates)

		assert.Len(t, got, 4)
		assert.Len(t, f.requests(), 4)
		assert.Equal(t, time.Second, time.Since(start))
	})
}

func TestLookupContainsAPanic(t *testing.T) {
	f := &fake{name: hacienda, panics: true}
	dates := []domain.Date{date(t, "2020-01-01"), date(t, "2026-10-06"), date(t, "2026-10-07")}

	got := lookup(t, service(f), dates)

	require.Len(t, got, 3)
	for _, d := range dates[:2] {
		err := got[d].err
		require.Error(t, err, d)
		assert.Equal(t, domain.KindInternal, domain.KindOf(err))
		var typed *domain.Error
		assert.NotErrorAs(t, err, &typed, "a tool has to log it")
		assert.ErrorContains(t, err, "service_test.go", "the stack says where")
		assert.NotContains(t, err.Error(), "198760543", "the value can hold an ID")
	}
	assert.Equal(t, domain.KindInvalidInput, domain.KindOf(got[dates[2]].err))
}
