package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckID(t *testing.T) {
	const (
		zeroNote  = "Ten digits that start with 0 are read as a cédula física written with its leading zero, which is dropped."
		asWritten = "Cédula jurídica and NITE are listed because the ten digits fit them as written, with the zero."
		bothNote  = "The format can't tell a cédula jurídica from a NITE: both can be 10 digits."

		letterNote = "Only new cédulas jurídicas have letters. Check that no letter here is a label or an O typed for a 0."

		juridicaFirst = "A cédula jurídica has 10 characters, written 1-3-6. A cédula física"
	)
	juridicaOrNITE := []IDType{IDJuridica, IDNITE}
	misplaced := []string{"digit may be missing, extra or misplaced", "server's own, not one of Hacienda's", "Don't retry without separators", "1-4-4", "1-3-6"}
	tests := []struct {
		name       string
		raw        string
		normalized string // empty when no type fits
		written    string
		types      []IDType
		notes      []string
		reason     []string // parts the reason must have, none if the ID is valid
	}{
		{name: "física", raw: "1-1234-0567", normalized: "112340567", types: []IDType{IDFisica}},
		{
			name: "física with its leading zero", raw: "01-0234-0567",
			normalized: "102340567", written: "0102340567",
			types: []IDType{IDFisica}, notes: []string{zeroNote},
		},
		{
			name: "leading zero without separators", raw: "0102340567",
			normalized: "102340567", written: "0102340567",
			types: []IDType{IDFisica, IDJuridica, IDNITE},
			notes: []string{zeroNote, asWritten, bothNote},
		},
		{
			name: "two leading zeros", raw: "0012345678",
			normalized: "0012345678", types: juridicaOrNITE, notes: []string{bothNote},
		},
		{name: "jurídica or NITE", raw: "4-000-004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "non-breaking hyphens", raw: "4\u2011000\u2011004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "en dashes", raw: "4\u2013000\u2013004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "minus signs", raw: "4\u2212000\u2212004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "non-breaking spaces", raw: "\u00a04\u00a0000\u202f004017 ", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "jurídica with letters", raw: "3-101-a00001", normalized: "3101A00001", types: []IDType{IDJuridica}, notes: []string{letterNote}},
		{name: "DIMEX of 11", raw: "15581234567", normalized: "15581234567", types: []IDType{IDDIMEX}},
		{name: "DIMEX of 12", raw: "155812345678", normalized: "155812345678", types: []IDType{IDDIMEX}},

		{name: "cut after the province only", raw: "1-12340567", normalized: "112340567", types: []IDType{IDFisica}},
		{name: "cut before the entry only", raw: "11234-0567", normalized: "112340567", types: []IDType{IDFisica}},
		{name: "jurídica cut after 4", raw: "4000-004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "jurídica cut after 1", raw: "4-000004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "spaced física", raw: "1 1234 0567", normalized: "112340567", types: []IDType{IDFisica}},
		{name: "spaced jurídica", raw: "4 - 000 - 004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "spaced DIMEX", raw: "1558 1234 5678", normalized: "155812345678", types: []IDType{IDDIMEX}},
		{
			name: "leading zero grouped as a jurídica", raw: "0-102-340567",
			normalized: "0102340567", types: juridicaOrNITE, notes: []string{bothNote},
		},
		{name: "known gap: jurídica with a digit too many", raw: "2100-0042005", normalized: "21000042005", types: []IDType{IDDIMEX}},
		{name: "40 characters", raw: "1-1234-0567" + strings.Repeat(" ", 29), normalized: "112340567", types: []IDType{IDFisica}},

		{name: "jurídica that lost a digit", raw: "3-101-12345", reason: misplaced},
		{name: "digit moved between groups", raw: "3-10-123456", reason: misplaced},
		{name: "long middle group", raw: "1-12345-0567", reason: misplaced},
		{name: "two digit province without a zero", raw: "12-0234-0567", reason: misplaced},
		{name: "jurídica without its 2", raw: "100-042005", reason: misplaced},
		{name: "jurídica without its 2, spaced", raw: "100 042005", reason: misplaced},
		{name: "one cut, one digit short", raw: "3101-12345", reason: misplaced},
		{name: "extra cut", raw: "3-101-12-345", reason: misplaced},
		{name: "extra cut in a jurídica", raw: "2-100-042-005", reason: misplaced},
		{name: "jurídica with a zero too many", raw: "2-100-0042005", reason: misplaced},
		{name: "jurídica grouped with a zero too many", raw: "2-0100-042005", reason: misplaced},
		{name: "física with two digits too many", raw: "1-1234-056789", reason: misplaced},
		{name: "one digit first is not a DIMEX", raw: "2-1000042005", reason: misplaced},

		{name: "12 digits from 0", raw: "012345678901", reason: []string{"9 digits", "11 or 12 digits"}},
		{name: "física without zeros", raw: "1-234-567", reason: []string{juridicaFirst, "make this 1-0234-0567: don't look that up"}},
		{name: "short jurídica or física", raw: "3-101-1234", reason: []string{juridicaFirst, "make this 3-0101-1234: don't look that up"}},
		{name: "short, not grouped as a jurídica", raw: "1-23-567", reason: []string{"make this 1-0023-0567"}},
		{name: "first group with its zero", raw: "01-234-0567", reason: []string{juridicaFirst, "make this 1-0234-0567"}},
		{name: "three groups, too long to pad", raw: "3-10-12345", reason: []string{"It fits no ID type. Cédula física:"}},
		{name: "punctuation", raw: "112340567; DROP", reason: []string{"only the letters A to Z and digits"}},
		{name: "dots", raw: "1.1234.0567", reason: []string{"spaces or dashes"}},
		{name: "Arabic digits", raw: "١٢٣٤٥٦٧٨٩", reason: []string{"only the letters A to Z and digits"}},
		{name: "empty", raw: "", reason: []string{"The ID is empty."}},
		{name: "only separators", raw: " --- ", reason: []string{"The ID is empty."}},
		{name: "41 characters", raw: "1-1234-0567" + strings.Repeat(" ", 30), reason: []string{"too long to be an ID"}},
		{name: "200 digits", raw: strings.Repeat("1", 200), reason: []string{"too long to be an ID"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckID(tt.raw)

			assert.Equal(t, tt.normalized, got.Normalized)
			assert.Equal(t, tt.written, got.Written)
			assert.Equal(t, tt.types, got.Types)
			assert.Equal(t, tt.notes, got.Notes)
			if len(tt.reason) == 0 {
				assert.Empty(t, got.Reason)
			}
			assert.NotContains(t, got.Reason, "bytes")
			for _, part := range tt.reason {
				assert.Contains(t, got.Reason, part)
			}
		})
	}
}

func TestIDTypeCode(t *testing.T) {
	for typ, code := range map[IDType]string{IDFisica: "01", IDJuridica: "02", IDDIMEX: "03", IDNITE: "04", "other": ""} {
		assert.Equal(t, code, typ.Code(), typ)
	}
}

func TestLookupNumber(t *testing.T) {
	tests := []struct {
		raw     string
		want    string
		kind    ErrorKind
		message string
		source  string
	}{
		{raw: "4-000-004017", want: "4000004017"},
		{raw: "01-0234-0567", want: "102340567"},
		{
			raw: "3-101-A00001", kind: KindNotSupported, source: "Ministerio de Hacienda",
			message: "Not supported by Hacienda's lookup yet. Only new cédulas jurídicas have letters. " +
				"Check that no letter here is a label or an O typed for a 0.",
		},
		{raw: "3-101-1234", kind: KindInvalidInput, message: CheckID("3-101-1234").Reason},
		{raw: "3-101-12345", kind: KindInvalidInput, message: CheckID("3-101-12345").Reason},
		{raw: "abc", kind: KindInvalidInput, message: CheckID("abc").Reason},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := LookupNumber(tt.raw)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.kind, KindOf(err))
			if tt.kind == "" {
				require.NoError(t, err)
				return
			}
			var e *Error
			require.True(t, errors.As(err, &e))
			assert.Equal(t, tt.message, e.Message)
			assert.Equal(t, tt.source, e.Source)
		})
	}
}

func TestOnly(t *testing.T) {
	tests := map[string]struct {
		raw        string
		typ        IDType
		normalized string
		written    string
		types      []IDType
		notes      int
		reason     string
	}{
		"fits":                     {raw: "4000004017", typ: IDNITE, normalized: "4000004017", types: []IDType{IDNITE}},
		"fits, with letters":       {raw: "4000ABC017", typ: IDJuridica, normalized: "4000ABC017", types: []IDType{IDJuridica}, notes: 1},
		"does not fit":             {raw: "4000004017", typ: IDDIMEX, normalized: "4000004017", reason: "It isn't a valid DIMEX. It fits: Cédula jurídica, NITE."},
		"leading zero, as written": {raw: "0102340567", typ: IDJuridica, normalized: "0102340567", types: []IDType{IDJuridica}},
		"leading zero, as física":  {raw: "0102340567", typ: IDFisica, normalized: "102340567", written: "0102340567", types: []IDType{IDFisica}, notes: 1},
		"leading zero, no fit":     {raw: "0102340567", typ: IDDIMEX, normalized: "102340567", written: "0102340567", notes: 1, reason: "It isn't a valid DIMEX."},
		"fits none":                {raw: "123", typ: IDFisica, reason: "It fits no ID type."},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := CheckID(tt.raw).Only(tt.typ)

			assert.Equal(t, tt.normalized, got.Normalized)
			assert.Equal(t, tt.written, got.Written)
			assert.Equal(t, tt.types, got.Types)
			assert.Len(t, got.Notes, tt.notes)
			if tt.reason == "" {
				assert.Empty(t, got.Reason)
			} else {
				assert.Contains(t, got.Reason, tt.reason)
			}
		})
	}
}

func TestIDTypeName(t *testing.T) {
	assert.Equal(t, "Cédula jurídica", IDJuridica.Name())
	assert.Empty(t, IDType("passport").Name())
}

func TestIDTypeOf(t *testing.T) {
	for _, typ := range []IDType{IDFisica, IDJuridica, IDDIMEX, IDNITE} {
		assert.Equal(t, typ, IDTypeOf(typ.Code()))
	}
	for _, code := range []string{"", "00", "05", "1", "fisica"} {
		assert.Empty(t, IDTypeOf(code), code)
	}
}
