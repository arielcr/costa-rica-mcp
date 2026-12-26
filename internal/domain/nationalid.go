package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// IDType is a kind of Costa Rican national ID.
type IDType string

// The kinds of national ID.
const (
	IDFisica   IDType = "fisica"
	IDJuridica IDType = "juridica"
	IDDIMEX    IDType = "dimex"
	IDNITE     IDType = "nite"
)

type idFormat struct {
	typ            IDType
	code           string
	name           string // in Spanish, as people call it
	minLen, maxLen int
	// breaks are the digit counts after which a separator may fall. Without
	// them, a mistyped ID could pass as another one. nil is the DIMEX, which
	// has no usual grouping.
	breaks        []int
	letters       bool // letters are allowed, not only digits
	noLeadingZero bool
	shape         string // the length rule, in words
}

// idFormats comes from Hacienda's "Anexos y Estructuras" v4.4. The order is the
// order of IDCheck.Types.
var idFormats = []idFormat{
	{
		typ: IDFisica, code: "01", name: "Cédula física", minLen: 9, maxLen: 9, breaks: []int{1, 5}, noLeadingZero: true,
		shape: "Cédula física: 9 digits, not starting with 0.",
	},
	{
		typ: IDJuridica, code: "02", name: "Cédula jurídica", minLen: 10, maxLen: 10, breaks: []int{1, 4}, letters: true,
		shape: "Cédula jurídica: 10 letters or digits.",
	},
	{
		typ: IDDIMEX, code: "03", name: "DIMEX", minLen: 11, maxLen: 12, noLeadingZero: true,
		shape: "DIMEX: 11 or 12 digits, not starting with 0.",
	},
	{
		typ: IDNITE, code: "04", name: "NITE", minLen: 10, maxLen: 10, breaks: []int{1, 4},
		shape: "NITE: 10 digits.",
	},
}

// Code returns Hacienda's code for the type, or "" for an unknown type.
func (t IDType) Code() string { return t.format().code }

// Name returns the Spanish name of the type, or "" for an unknown type.
func (t IDType) Name() string { return t.format().name }

// IDTypeOf returns the type that has Hacienda's code, or "" for an unknown code.
func IDTypeOf(code string) IDType {
	for _, f := range idFormats {
		if f.code == code {
			return f.typ
		}
	}
	return ""
}

// format returns the format of t, which is empty for an unknown type.
func (t IDType) format() idFormat {
	for _, f := range idFormats {
		if f.typ == t {
			return f
		}
	}
	return idFormat{}
}

// IDCheck is what the format of an ID says about it. It doesn't say that the ID
// exists.
type IDCheck struct {
	Normalized string   // upper-cased, without separators, empty if it fits no type
	Written    string   // the ID as written without separators, only when it differs from Normalized
	Types      []IDType // every type the format fits, física first
	Notes      []string
	Reason     string // why it fits none
}

// maxIDInput is far more than any ID with its separators needs.
const maxIDInput = 40

const lettersNote = "Only new cédulas jurídicas have letters. Check that no letter here is a label or an O typed for a 0."

// CheckID checks an ID, written as people write it, against the known formats.
func CheckID(raw string) IDCheck {
	// Long or odd input is never echoed back.
	if len(raw) > maxIDInput {
		return IDCheck{Reason: "The input is too long to be an ID. Send only the ID."}
	}
	groups := strings.FieldsFunc(raw, isIDSeparator)
	id := strings.Join(groups, "")
	if strings.ContainsFunc(id, func(r rune) bool { return !isASCIIDigit(r) && !isASCIILetter(r) }) {
		return IDCheck{Reason: "An ID has only the letters A to Z and digits, which may be separated by spaces or dashes."}
	}
	if id == "" {
		return IDCheck{Reason: "The ID is empty."}
	}
	id = strings.ToUpper(id)
	breaks := separatorBreaks(groups)

	c := IDCheck{Normalized: id, Types: idTypes(id, breaks)}
	// A common way to write a cédula física is with a zero in front.
	if len(id) == 10 && id[0] == '0' && slices.Contains(idTypes(id[1:], shift(breaks)), IDFisica) {
		c.Normalized, c.Written = id[1:], id
		c.Types = append([]IDType{IDFisica}, c.Types...)
	}
	// An ID that fits no type is not echoed: its digits alone may be another
	// person's ID.
	if len(c.Types) == 0 {
		return IDCheck{Reason: noIDReason(id, groups)}
	}
	c.Notes = c.notes()
	return c
}

// Only narrows the check to one type, for a caller who knows which one the ID
// should be. If the ID fits other types instead, Types is empty and Reason
// names them.
func (c IDCheck) Only(t IDType) IDCheck {
	if len(c.Types) == 0 {
		return c
	}
	if !slices.Contains(c.Types, t) {
		names := make([]string, len(c.Types))
		for i, other := range c.Types {
			names[i] = other.Name()
		}
		c.Reason = fmt.Sprintf("It isn't a valid %s. It fits: %s.", t.Name(), strings.Join(names, ", "))
		c.Types = nil
	} else {
		// Only a cédula física drops the leading zero.
		if t != IDFisica && c.Written != "" {
			c.Normalized, c.Written = c.Written, ""
		}
		c.Types = []IDType{t}
	}
	c.Notes = c.notes()
	return c
}

// notes says what the reader should know about how the ID was read.
func (c IDCheck) notes() []string {
	var notes []string
	if c.Written != "" {
		notes = append(notes,
			"Ten digits that start with 0 are read as a cédula física written with its leading zero, which is dropped.")
		if len(c.Types) > 1 {
			notes = append(notes,
				"Cédula jurídica and NITE are listed because the ten digits fit them as written, with the zero.")
		}
	}
	if slices.Contains(c.Types, IDJuridica) && slices.Contains(c.Types, IDNITE) {
		notes = append(notes, "The format can't tell a cédula jurídica from a NITE: both can be 10 digits.")
	}
	if !isDigits(c.Normalized) {
		notes = append(notes, lettersNote)
	}
	return notes
}

// LookupNumber returns the digits to look an ID up with. It fails with
// KindInvalidInput if the ID fits no format, and with KindNotSupported if it has
// letters.
func LookupNumber(raw string) (string, error) {
	c := CheckID(raw)
	if len(c.Types) == 0 {
		return "", &Error{Kind: KindInvalidInput, Message: c.Reason}
	}
	if !isDigits(c.Normalized) {
		return "", &Error{
			Kind:    KindNotSupported,
			Message: "Not supported by Hacienda's lookup yet. " + lettersNote,
			Source:  Hacienda,
		}
	}
	return c.Normalized, nil
}

// idTypes returns the types whose format id fits, with separators after the
// digit counts in breaks. id holds only ASCII digits and upper-case letters.
func idTypes(id string, breaks []int) []IDType {
	var types []IDType
	for _, f := range idFormats {
		if len(id) < f.minLen || len(id) > f.maxLen ||
			!f.letters && !isDigits(id) ||
			f.noLeadingZero && id[0] == '0' ||
			!fitsBreaks(f.breaks, breaks) {
			continue
		}
		types = append(types, f.typ)
	}
	return types
}

func fitsBreaks(allowed, breaks []int) bool {
	if allowed == nil {
		// One digit and a separator is how a cédula is written, not a DIMEX.
		return len(breaks) == 0 || breaks[0] != 1
	}
	return !slices.ContainsFunc(breaks, func(b int) bool { return !slices.Contains(allowed, b) })
}

// separatorBreaks returns how many characters come before each separator.
func separatorBreaks(groups []string) []int {
	var breaks []int
	n := 0
	for _, g := range groups[:len(groups)-1] {
		n += len(g)
		breaks = append(breaks, n)
	}
	return breaks
}

// shift moves the separators to where they are without the first character.
func shift(breaks []int) []int {
	shifted := make([]int, len(breaks))
	for i, b := range breaks {
		shifted[i] = b - 1
	}
	return shifted
}

// noIDReason helps the reader fix an ID that fits no format. Missing digits are
// never filled in, because a guess could name a stranger. The full form shown is
// only how to write it, and the reader is sent back to the document.
func noIDReason(id string, groups []string) string {
	if full, ok := fullFisica(groups); ok {
		return "It fits no ID type: digits are missing, and they are never filled in. " +
			"Ask for the number as the document shows it. " +
			"A cédula jurídica has 10 characters, written 1-3-6. " +
			"A cédula física is written 1-4-4 with its zeros, which would make this " + full +
			": don't look that up unless the document shows it."
	}
	// Some type has this length, so the separators are what is wrong.
	if len(groups) > 1 && len(idTypes(id, nil)) > 0 {
		return "The separators fit no ID type, so a digit may be missing, extra or misplaced. " +
			"This check is this server's own, not one of Hacienda's rules. " +
			"Don't retry without separators, because the digits alone can be another person's ID. " +
			"Ask for the number as the document shows it. " +
			"A cédula física is written 1-4-4, and a cédula jurídica or a NITE 1-3-6."
	}
	reason := "It fits no ID type."
	for _, f := range idFormats {
		reason += " " + f.shape
	}
	return reason
}

// fullFisica writes three groups with a short one as a cédula física, 1-4-4.
func fullFisica(groups []string) (string, bool) {
	if len(groups) != 3 || !isDigits(strings.Join(groups, "")) {
		return "", false
	}
	province, book, entry := strings.TrimPrefix(groups[0], "0"), groups[1], groups[2]
	if len(province) != 1 || province == "0" || len(book) > 4 || len(entry) > 4 || len(book)+len(entry) == 8 {
		return "", false
	}
	pad := func(s string) string { return strings.Repeat("0", 4-len(s)) + s }
	return province + "-" + pad(book) + "-" + pad(entry), true
}

func isIDSeparator(r rune) bool {
	return unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) || r == '\u2212' // minus sign
}

func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }

func isASCIILetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

func isDigits(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !isASCIIDigit(r) })
}
