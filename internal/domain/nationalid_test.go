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
	)
	juridicaOrNITE := []IDType{IDJuridica, IDNITE}
	groupsReason := []string{"The groups fit no ID type", "1-4-4", "1-3-6", "Check the number against the document"}
	tests := []struct {
		name       string
		raw        string
		normalized string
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
		{name: "jurídica with letters", raw: "3-101-a00001", normalized: "3101A00001", types: []IDType{IDJuridica}},
		{name: "DIMEX of 11", raw: "15581234567", normalized: "15581234567", types: []IDType{IDDIMEX}},
		{name: "DIMEX of 12", raw: "155812345678", normalized: "155812345678", types: []IDType{IDDIMEX}},

		{name: "12 digits from 0", raw: "012345678901", normalized: "012345678901", reason: []string{"9 digits", "11 or 12 digits"}},
		{
			name: "física without zeros", raw: "1-234-567", normalized: "1234567",
			reason: []string{"1-0234-0567", "Check the document"},
		},
		{
			name: "short jurídica or física", raw: "3-101-1234", normalized: "31011234",
			reason: []string{"3-0101-1234", "A cédula jurídica has 10 characters", "Check the document"},
		},
		{
			name: "first group with its zero", raw: "01-234-0567", normalized: "012340567",
			reason: []string{"1-0234-0567"},
		},
		{name: "jurídica that lost a digit", raw: "3-101-12345", normalized: "310112345", reason: groupsReason},
		{name: "digit moved between groups", raw: "3-10-123456", normalized: "310123456", reason: groupsReason},
		{name: "long middle group", raw: "1-12345-0567", normalized: "1123450567", reason: groupsReason},
		{name: "two digit province without a zero", raw: "12-0234-0567", normalized: "1202340567", reason: groupsReason},
		{name: "spaced física", raw: "1 1234 0567", normalized: "112340567", types: []IDType{IDFisica}},
		{name: "spaced jurídica", raw: "4 - 000 - 004017", normalized: "4000004017", types: juridicaOrNITE, notes: []string{bothNote}},
		{name: "spaced DIMEX", raw: "1558 1234 5678", normalized: "155812345678", types: []IDType{IDDIMEX}},
		{
			name: "leading zero grouped as a jurídica", raw: "0-102-340567",
			normalized: "0102340567", types: juridicaOrNITE, notes: []string{bothNote},
		},
		{name: "two groups have no rule", raw: "3101-12345", normalized: "310112345", types: []IDType{IDFisica}},
		{name: "four groups have no rule", raw: "3-101-12-345", normalized: "310112345", types: []IDType{IDFisica}},
		{name: "three groups, too long to pad", raw: "3-10-12345", normalized: "31012345", reason: []string{"It fits no ID type. Cédula física:"}},
		{name: "punctuation", raw: "112340567; DROP", reason: []string{"only the letters A to Z and digits"}},
		{name: "dots", raw: "1.1234.0567", reason: []string{"spaces or dashes"}},
		{name: "Arabic digits", raw: "١٢٣٤٥٦٧٨٩", reason: []string{"only the letters A to Z and digits"}},
		{name: "empty", raw: "", reason: []string{"It fits no ID type"}},
		{name: "too long", raw: strings.Repeat("1", 200), reason: []string{"longer than 40 bytes"}},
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
	}{
		{raw: "4-000-004017", want: "4000004017"},
		{raw: "01-0234-0567", want: "102340567"},
		{raw: "3-101-A00001", kind: KindNotSupported, message: "Not supported by Hacienda's lookup yet"},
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
		})
	}
}
