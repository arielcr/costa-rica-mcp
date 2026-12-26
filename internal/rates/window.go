package rates

import (
	"slices"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	// margin is how far around a date the closest rates are looked for, for the
	// message of a date without one.
	margin = 7
	// maxWindow is the most days that one request of history asks for.
	maxWindow = 366
)

// window is a range of days, both included.
type window struct {
	From, To domain.Date
}

// windows groups past dates into as few ranges as it can, so that a batch makes
// few requests. Each date has its margin on both sides, but no range goes past
// yesterday. It depends on the dates alone, never on what is cached, so that the
// same batch always gets the same answer.
func windows(dates []domain.Date, yesterday domain.Date) []window {
	var ws []window
	for _, d := range slices.SortedFunc(slices.Values(dates), domain.Date.Compare) {
		to := d.AddDays(margin)
		if to.Compare(yesterday) > 0 {
			to = yesterday
		}
		if last := len(ws) - 1; last >= 0 && ws[last].From.DaysUntil(to) < maxWindow {
			ws[last].To = to
			continue
		}
		ws = append(ws, window{From: d.AddDays(-margin), To: to})
	}
	return ws
}
