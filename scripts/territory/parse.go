package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// place is a province, canton or district. The length of the code tells which.
type place struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Law     *law     `json:"law,omitempty"`
}

var (
	provinceRe = regexp.MustCompile(`^\s*PROVINCIA DE\s+(.+?)\s*$`)
	cantonRe   = regexp.MustCompile(`^\s*CANT[ÓO]N\s+(\d)(\d{2})\s*:\s*(.+?)\s*$`)
	// "101 01 CARMEN: ...". The decree has one "205 06: SAN JOSÉ:", hence
	// the optional colon.
	districtRe = regexp.MustCompile(`^\s*(\d{3})\s+(\d{2}):?\s+([^:]+?):`)
	// Follows every canton header. Some cantons lack the "y".
	lawsRe = regexp.MustCompile(`^\s*Leyes( y)? decretos de creación y modificaciones:\s*$`)
	// A code that lost its district says so instead of a name.
	vacantRe = regexp.MustCompile(`^\s*(\d{3})\s+(\d{2})\s+Se declara desierto\b`)

	// Every line that starts like these must match in full, or the build stops.
	cantonStartRe   = regexp.MustCompile(`^\s*CANT[ÓO]N`)
	districtStartRe = regexp.MustCompile(`^\s*\d{3}\s+\d{2}\b`)

	// The only lower case word in the names of the decree is the "o" of
	// "SAN JOSÉ o PIZOTE".
	nameRe = regexp.MustCompile(`^\p{Lu}+( (o|\p{Lu}+))*$`)
)

// expectation is the only line that may follow a header, blank lines aside.
// Anything else can be the rest of a name that wrapped, which would otherwise
// be cut without a trace.
type expectation struct {
	re   *regexp.Regexp
	what string
}

var (
	firstCanton = &expectation{cantonStartRe, "a canton"}
	lawsHeading = &expectation{lawsRe, "the laws of the canton"}
)

// parser reads the lines of the decree in order. Everything belongs to the last
// province and canton seen.
type parser struct {
	places []place
	seen   map[string]bool
	next   *expectation // what the line after a header must be

	province     string // name of the last header
	provinceCode string // empty until the first canton gives it
	canton       string // code of the last canton
	district     int    // number of the last district or vacant code
}

// parseDecree returns the places of the text that pdftotext extracts from the
// decree. It fails on any line it doesn't fully understand: a missing district
// is worse than a failed build.
func parseDecree(text string) ([]place, error) {
	_, body, found := strings.Cut(text, "N° 44882")
	if !found {
		return nil, errors.New("start of the decree not found")
	}
	body, _, found = strings.Cut(body, "D44882-")
	if !found {
		return nil, errors.New("end of the decree not found")
	}

	p := parser{seen: map[string]bool{}}
	for line := range strings.Lines(body) {
		if err := p.line(strings.TrimRight(line, "\r\n")); err != nil {
			return nil, fmt.Errorf("line %q: %w", strings.TrimSpace(line), err)
		}
	}
	if p.next != nil {
		return nil, fmt.Errorf("expected %s before the end", p.next.what)
	}
	return p.places, nil
}

func (p *parser) line(line string) error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	if p.next != nil {
		if !p.next.re.MatchString(line) {
			return fmt.Errorf("expected %s", p.next.what)
		}
		p.next = nil
	}
	if m := provinceRe.FindStringSubmatch(line); m != nil {
		p.province, p.provinceCode, p.canton = m[1], "", ""
		p.next = firstCanton
		return nil
	}
	if cantonStartRe.MatchString(line) {
		return p.cantonLine(line)
	}
	if districtStartRe.MatchString(line) {
		return p.districtLine(line)
	}
	return nil
}

func (p *parser) cantonLine(line string) error {
	m := cantonRe.FindStringSubmatch(line)
	if m == nil {
		return errors.New("unreadable canton")
	}
	if p.province == "" {
		return errors.New("canton before any province")
	}
	if p.provinceCode == "" {
		p.provinceCode = m[1]
		if err := p.add(p.provinceCode, p.province); err != nil {
			return err
		}
	} else if m[1] != p.provinceCode {
		return fmt.Errorf("canton outside province %s", p.provinceCode)
	}
	p.canton, p.district = m[1]+m[2], 0
	p.next = lawsHeading
	return p.add(p.canton, m[3])
}

func (p *parser) districtLine(line string) error {
	m, vacant := vacantRe.FindStringSubmatch(line), true
	if m == nil {
		m, vacant = districtRe.FindStringSubmatch(line), false
	}
	if m == nil {
		return errors.New("unreadable district")
	}
	if m[1] != p.canton {
		return fmt.Errorf("district outside canton %s", p.canton)
	}
	// The numbers have no gaps, because vacant codes are listed too.
	p.district++
	if n, err := strconv.Atoi(m[2]); err != nil || n != p.district {
		return fmt.Errorf("expected district %s%02d", p.canton, p.district)
	}
	if vacant {
		return nil
	}
	return p.add(m[1]+m[2], m[3])
}

func (p *parser) add(code, name string) error {
	if p.seen[code] {
		return fmt.Errorf("code %s is there twice", code)
	}
	name = strings.Join(strings.Fields(name), " ")
	if !nameRe.MatchString(name) {
		return fmt.Errorf("unexpected name %q", name)
	}
	p.seen[code] = true
	p.places = append(p.places, place{Code: code, Name: properCase(name)})
	return nil
}

var particles = []string{"de", "del", "la", "las", "los", "el", "y", "e", "o"}

// Names that the rules of properCase would get wrong.
var properNames = map[string]string{
	"LEÓN XIII":                "León XIII",
	"SAN ISIDRO DE EL GENERAL": "San Isidro de El General",
	"VALLE LA ESTRELLA":        "Valle La Estrella",
}

// properCase turns a name in capitals into the way it is written.
func properCase(name string) string {
	words := strings.Fields(name)
	if proper, ok := properNames[strings.Join(words, " ")]; ok {
		return proper
	}
	for i, word := range words {
		word = strings.ToLower(word)
		if i == 0 || !slices.Contains(particles, word) {
			first, size := utf8.DecodeRuneInString(word)
			word = string(unicode.ToUpper(first)) + word[size:]
		}
		words[i] = word
	}
	return strings.Join(words, " ")
}
