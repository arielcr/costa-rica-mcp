package territory

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const (
	maxResults    = 25
	maxQuery      = 100 // characters
	maxCandidates = 10  // listed for an ambiguous parent
)

// Query says what to look for. Every field is optional.
type Query struct {
	Text   string // a name or a code
	Level  Level
	Within string // a province or a canton, by name or code
}

// Result is what a Query finds.
type Result struct {
	Places    []Place  `json:"places"`
	Total     int      `json:"total"` // every match, also those left out
	Truncated bool     `json:"truncated"`
	Notes     []string `json:"notes,omitempty"`
}

// Find returns the places that match q, the widest level first and then by
// code. Without a text it lists the provinces, the places of a level or what a
// parent contains. It fails with a *domain.Error.
func (d *Dataset) Find(q Query) (Result, error) {
	if q.Level != "" && depth(q.Level) == 0 {
		return Result{}, invalidInput("level must be province, canton or district")
	}
	if err := check("query", q.Text, "give a name or a code, or leave it out to list places"); err != nil {
		return Result{}, err
	}
	if err := check("within", q.Within, "give a province or a canton, by name or code, or leave it out"); err != nil {
		return Result{}, err
	}

	parent, entries, notes, err := d.scope(q)
	if err != nil {
		return Result{}, err
	}

	level := q.Level
	if level == "" && q.Text == "" {
		// A list shows one level: the one just below the parent.
		level = LevelProvince
		if parent != nil {
			level = levelBelow(parent.Level)
		}
	}
	if level != "" {
		entries = filter(entries, func(e entry) bool { return e.place.Level == level })
	}
	if q.Text != "" {
		entries = match(entries, q.Text)
		if len(entries) == 0 {
			return Result{}, notFound(q, parent)
		}
	}

	result := Result{Total: len(entries), Truncated: len(entries) > maxResults, Notes: notes}
	for _, e := range entries[:min(len(entries), maxResults)] {
		result.Places = append(result.Places, e.place.clone())
	}
	return result, nil
}

// scope returns what q.Within narrows the search to: the parent it names, nil
// without one, the entries to search and what to say about the choice.
func (d *Dataset) scope(q Query) (*Place, []entry, []string, error) {
	if q.Within == "" {
		return nil, d.entries, nil, nil
	}
	p, note, err := d.parent(q.Within)
	if err != nil {
		return nil, nil, nil, err
	}
	if q.Level != "" && depth(q.Level) <= depth(p.Level) {
		use := string(levelBelow(p.Level))
		if p.Level == LevelProvince {
			use += " or district"
		}
		return nil, nil, nil, invalidInput("level %s is not below %s: use %s, or omit level", q.Level, describe(p), use)
	}
	var notes []string
	if note != "" {
		notes = []string{note}
	}
	inside := filter(d.entries, func(e entry) bool {
		return e.place.Code != p.Code && strings.HasPrefix(e.place.Code, p.Code)
	})
	return &p, inside, notes, nil
}

// parent returns the province or canton that within names, and a note if it had
// to choose.
func (d *Dataset) parent(within string) (Place, string, error) {
	found := match(filter(d.entries, func(e entry) bool { return e.place.Level != LevelDistrict }), within)
	switch {
	case len(found) == 0:
		return Place{}, "", &domain.Error{Kind: domain.KindNotFound, Message: fmt.Sprintf(
			"no province or canton matches within %s. %s", quote(within), withinHint(within))}
	case len(found) == 1:
		return found[0].place, "", nil
	// Six provinces share their name with one of their cantons.
	case len(found) == 2 && found[0].place.Level == LevelProvince && found[1].place.Level == LevelCanton &&
		found[0].place.Name == found[1].place.Name:
		return found[0].place, fmt.Sprintf(
			"%q is a province and also a canton. The province was used. For the canton, set within to its code, %s.",
			found[0].place.Name, found[1].place.Code), nil
	}

	var candidates []string
	for _, e := range found[:min(len(found), maxCandidates)] {
		p := e.place
		candidate := fmt.Sprintf("%s %s %s", p.Level, p.Code, p.Name)
		if p.Level == LevelCanton {
			candidate += " (" + p.Path[0] + ")"
		}
		candidates = append(candidates, candidate)
	}
	list := strings.Join(candidates, ", ")
	if left := len(found) - len(candidates); left > 0 {
		list += fmt.Sprintf(" and %d more", left)
	}
	return Place{}, "", invalidInput("within %s matches more than one place: %s. Use the full name or the code.", quote(within), list)
}

// match returns the entries that text names: by code if it is all digits, else
// by name or alias. Partial names count only when no name is exact.
func match(entries []entry, text string) []entry {
	key := normalize(text)
	if isCode(key) {
		return filter(entries, func(e entry) bool { return e.place.Code == key })
	}
	exact := filter(entries, func(e entry) bool { return slices.Contains(e.keys, key) })
	if len(exact) > 0 {
		return exact
	}
	return filter(entries, func(e entry) bool {
		return slices.ContainsFunc(e.keys, func(k string) bool { return strings.Contains(k, key) })
	})
}

// isCode reports whether a normalized text is a code and not a name.
func isCode(key string) bool {
	return strings.Trim(key, "0123456789") == ""
}

// filter returns the entries to keep, in their order.
func filter(entries []entry, keep func(entry) bool) []entry {
	var kept []entry
	for _, e := range entries {
		if keep(e) {
			kept = append(kept, e)
		}
	}
	return kept
}

// normalize makes names comparable: no accents, one case, single spaces.
func normalize(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
	return strings.Join(strings.Fields(s), " ")
}

// check rejects a text that was given but can't name anything.
func check(field, value, hint string) error {
	switch {
	case value == "":
		return nil
	case utf8.RuneCountInString(value) > maxQuery:
		return invalidInput("%s is longer than %d characters: %s", field, maxQuery, hint)
	case !strings.ContainsFunc(value, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }):
		return invalidInput("%s has no letters or digits: %s", field, hint)
	}
	return nil
}

func notFound(q Query, parent *Place) error {
	what := "place"
	if q.Level != "" {
		what = string(q.Level)
	}
	if parent != nil {
		what += " of " + describe(*parent)
	}

	var hint string
	switch {
	case strings.Contains(q.Text, ","):
		hint = "Give one name in query, and put its canton or province in within"
	case namesItsKind(q.Text):
		hint = "Give the name alone and use level for the kind of place"
	default:
		hint = "Matching ignores case and accents: check the spelling or try part of the name"
		if isCode(normalize(q.Text)) {
			hint = "A code has 1 digit for a province, 3 for a canton and 5 for a district"
		}
		if q.Level != "" || parent != nil {
			hint += ". You can also search without level and within"
		}
	}
	return &domain.Error{Kind: domain.KindNotFound, Message: fmt.Sprintf("no %s matches %s. %s", what, quote(q.Text), hint)}
}

// withinHint says how to fix a within that matches nothing.
func withinHint(within string) string {
	switch {
	case strings.Contains(within, ","):
		return "Give one name or code in within: the canton or the province alone"
	case namesItsKind(within):
		return "Give the name alone in within, without the kind of place"
	}
	return "within takes a province or a canton, by name or code (1 or 3 digits)"
}

// namesItsKind reports whether text is written like "cantón de Barva" or
// "distrito Carmen".
func namesItsKind(text string) bool {
	first, _, _ := strings.Cut(normalize(text), " ")
	return first == "provincia" || first == "canton" || first == "distrito"
}

// describe names a place in a message, such as "canton 402 (Barva)".
func describe(p Place) string {
	return fmt.Sprintf("%s %s (%s)", p.Level, p.Code, p.Name)
}

// quote quotes what the caller typed in a message. Only characters that a name
// could have are kept, so that the text can't pass for anything else.
func quote(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" .,-'()/", r) {
			return r
		}
		return -1
	}, strings.Join(strings.Fields(norm.NFC.String(s)), " "))
	runes := []rune(s)
	return `"` + string(runes[:min(len(runes), maxQuery)]) + `"`
}

// levelBelow returns the level of what a province or a canton contains.
func levelBelow(l Level) Level {
	if l == LevelProvince {
		return LevelCanton
	}
	return LevelDistrict
}

// depth returns 1 for a province, 2 for a canton, 3 for a district and 0 for
// anything else.
func depth(l Level) int {
	return slices.Index([]Level{LevelProvince, LevelCanton, LevelDistrict}, l) + 1
}

func invalidInput(format string, args ...any) error {
	return &domain.Error{Kind: domain.KindInvalidInput, Message: fmt.Sprintf(format, args...)}
}
