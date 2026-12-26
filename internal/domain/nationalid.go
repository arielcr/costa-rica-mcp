package domain

import (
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

// idFormats comes from Hacienda's "Anexos y Estructuras" v4.4. The order is the
// order of IDCheck.Types.
var idFormats = []struct {
	typ            IDType
	code           string
	minLen, maxLen int
	groups         []int // group lengths when written in three groups, nil if any
	letters        bool  // letters are allowed, not only digits
	noLeadingZero  bool
	shape          string // the length rule, in words
}{
	{IDFisica, "01", 9, 9, []int{1, 4, 4}, false, true, "Cédula física: 9 digits, not starting with 0."},
	{IDJuridica, "02", 10, 10, []int{1, 3, 6}, true, false, "Cédula jurídica: 10 letters or digits."},
	{IDDIMEX, "03", 11, 12, nil, false, true, "DIMEX: 11 or 12 digits, not starting with 0."},
	{IDNITE, "04", 10, 10, []int{1, 3, 6}, false, false, "NITE: 10 digits."},
}

// Code returns Hacienda's code for the type, or "" for an unknown type.
func (t IDType) Code() string {
	for _, f := range idFormats {
		if f.typ == t {
			return f.code
		}
	}
	return ""
}

// IDCheck is what the format of an ID says about it. It doesn't say that the ID
// exists.
type IDCheck struct {
	Normalized string   // upper-cased, without separators
	Written    string   // the ID as written without separators, only when it differs from Normalized
	Types      []IDType // every type the format fits, física first
	Notes      []string
	Reason     string // why it fits none
}

// maxIDInput is far more than any ID with its separators needs.
const maxIDInput = 40

// CheckID checks an ID, written as people write it, against the known formats.
func CheckID(raw string) IDCheck {
	// Long or odd input is never echoed back.
	if len(raw) > maxIDInput {
		return IDCheck{Reason: "The input is longer than 40 bytes, too long to be an ID. Send only the ID."}
	}
	groups := strings.FieldsFunc(raw, isIDSeparator)
	id := strings.Join(groups, "")
	if strings.ContainsFunc(id, func(r rune) bool { return !isASCIIDigit(r) && !isASCIILetter(r) }) {
		return IDCheck{Reason: "An ID has only the letters A to Z and digits, which may be separated by spaces or dashes."}
	}
	id = strings.ToUpper(id)

	c := IDCheck{Normalized: id}
	// A common way to write a cédula física is with a zero in front.
	if len(id) == 10 && id[0] == '0' && slices.Contains(withGroups(idTypes(id[1:]), dropZero(groups)), IDFisica) {
		c.Normalized, c.Written = id[1:], id
		// The types that fit the digits as written are listed whatever the
		// grouping, which was the física's.
		c.Types = append([]IDType{IDFisica}, idTypes(id)...)
		c.Notes = append(c.Notes,
			"Ten digits that start with 0 are read as a cédula física written with its leading zero, which is dropped.",
			"Cédula jurídica and NITE are listed because the ten digits fit them as written, with the zero.")
	} else {
		c.Types = withGroups(idTypes(id), groups)
	}
	if slices.Contains(c.Types, IDJuridica) && slices.Contains(c.Types, IDNITE) {
		c.Notes = append(c.Notes, "The format can't tell a cédula jurídica from a NITE: both can be 10 digits.")
	}
	if len(c.Types) == 0 {
		c.Reason = noIDReason(id, groups)
	}
	return c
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
			Message: "Not supported by Hacienda's lookup yet",
			Source:  "Ministerio de Hacienda",
		}
	}
	return c.Normalized, nil
}

// idTypes returns the types whose format id fits. id holds only ASCII digits and
// upper-case letters.
func idTypes(id string) []IDType {
	var types []IDType
	for _, f := range idFormats {
		if len(id) < f.minLen || len(id) > f.maxLen ||
			!f.letters && !isDigits(id) ||
			f.noLeadingZero && id[0] == '0' {
			continue
		}
		types = append(types, f.typ)
	}
	return types
}

// withGroups drops the types that are not written in these groups. Without it, a
// cédula jurídica that lost a digit would pass as a cédula física. Only an ID in
// three groups says which type was meant.
func withGroups(types []IDType, groups []string) []IDType {
	if len(groups) != 3 {
		return types
	}
	lengths := []int{len(groups[0]), len(groups[1]), len(groups[2])}
	var fit []IDType
	for _, f := range idFormats {
		if slices.Contains(types, f.typ) && (f.groups == nil || slices.Equal(f.groups, lengths)) {
			fit = append(fit, f.typ)
		}
	}
	return fit
}

// dropZero returns the groups without the first character, the leading zero.
func dropZero(groups []string) []string {
	g := slices.Clone(groups)
	g[0] = g[0][1:]
	return g
}

// noIDReason helps the reader fix an ID that fits no format. Missing digits are
// never filled in, because a guess could name a stranger. The full form shown is
// only how to write it, and the reader is sent back to the document.
func noIDReason(id string, groups []string) string {
	if full, ok := fullFisica(groups); ok {
		return "It fits no ID type, and missing digits are never filled in. Check the document. " +
			"A cédula física is written 1-4-4 with its zeros, like " + full + " if that is what the document says. " +
			"A cédula jurídica has 10 characters, written 1-3-6."
	}
	// The length is right for some type, so the groups are what is wrong.
	if len(groups) == 3 && len(idTypes(id)) > 0 {
		return "The groups fit no ID type. A cédula física is written 1-4-4, and a cédula jurídica or a NITE 1-3-6. " +
			"Check the number against the document, since a digit may be missing, extra or misplaced."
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
