package territory

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func codes(places []Place) []string {
	var got []string
	for _, p := range places {
		got = append(got, p.Code)
	}
	return got
}

func names(refs []Ref) []string {
	var got []string
	for _, r := range refs {
		got = append(got, r.Name)
	}
	return got
}

func TestFind(t *testing.T) {
	d := dataset(t)

	tests := map[string]struct {
		query Query
		codes []string
		total int
		notes []string
	}{
		"canton":                  {query: Query{Text: "Barva", Level: LevelCanton}, codes: []string{"402"}, total: 1},
		"every level":             {query: Query{Text: "Barva"}, codes: []string{"402", "40201"}, total: 2},
		"alias":                   {query: Query{Text: "Pejibaye"}, codes: []string{"11907", "30403"}, total: 2},
		"alias within a province": {query: Query{Text: "los angeles", Level: LevelDistrict, Within: "Heredia"}, codes: []string{"40504"}, total: 1, notes: []string{`"Heredia" is a province and also a canton. The province was used. For the canton, set within to its code, 401.`}},
		"both halves of a name":   {query: Query{Text: "Guadalupe"}, codes: []string{"10801", "21104", "30106"}, total: 3},
		"code":                    {query: Query{Text: "50405"}, codes: []string{"50405"}, total: 1},
		"provinces":               {query: Query{}, codes: []string{"1", "2", "3", "4", "5", "6", "7"}, total: 7},
		"partial":                 {query: Query{Text: "Barv"}, codes: []string{"402", "40201"}, total: 2},
		"a parent is no district": {query: Query{Within: "San Rafael", Level: LevelDistrict}, codes: []string{"40501", "40502", "40503", "40504", "40505"}, total: 5},
		"within a partial name":   {query: Query{Within: "Barv"}, codes: []string{"40201", "40202", "40203", "40204", "40205", "40206", "40207"}, total: 7},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := d.Find(tt.query)

			require.NoError(t, err)
			assert.Equal(t, tt.codes, codes(got.Places))
			assert.Equal(t, tt.total, got.Total)
			assert.False(t, got.Truncated)
			assert.Equal(t, tt.notes, got.Notes)
		})
	}
}

func TestFindDoubleNames(t *testing.T) {
	d := dataset(t)

	tests := map[string]string{
		"Guadalupe":     "30106",
		"arenilla":      "30106",
		"San Francisco": "30105",
		"Aguacaliente":  "30105",
		"San José":      "21303",
		"Pizote":        "21303",
	}
	for text, code := range tests {
		got, err := d.Find(Query{Text: text, Level: LevelDistrict})

		require.NoError(t, err, text)
		assert.Contains(t, codes(got.Places), code, text)
		assert.False(t, got.Truncated, text)
	}

	got, err := d.Find(Query{Text: "30106"})
	require.NoError(t, err)
	assert.Equal(t, "Guadalupe o Arenilla", got.Places[0].Name)
	assert.Empty(t, got.Places[0].Aliases, "half a name is not an alias")
}

func TestFindDescribesAPlace(t *testing.T) {
	d := dataset(t)

	got, err := d.Find(Query{Text: "Barva", Level: LevelCanton})
	require.NoError(t, err)
	barva := got.Places[0]
	assert.Equal(t, LevelCanton, barva.Level)
	assert.Equal(t, []string{"Heredia", "Barva"}, barva.Path)
	assert.Equal(t, []string{
		"Barva", "San Pedro", "San Pablo", "San Roque", "Santa Lucía", "San José de la Montaña", "Puente Salas",
	}, names(barva.Children))
	assert.Equal(t, "40201", barva.Children[0].Code)
	assert.Nil(t, barva.Law)

	got, err = d.Find(Query{Text: "50405"})
	require.NoError(t, err)
	assert.Equal(t, "Pijije", got.Places[0].Name)
	assert.Equal(t, []string{"Guanacaste", "Bagaces", "Pijije"}, got.Places[0].Path)
	assert.Empty(t, got.Places[0].Children)
	require.NotNil(t, got.Places[0].Law)
	assert.Equal(t, "Ley 10688", got.Places[0].Law.Name)
}

func TestFindIgnoresCaseAndAccents(t *testing.T) {
	d := dataset(t)

	want, err := d.Find(Query{Text: "san jose"})
	require.NoError(t, err)
	assert.Equal(t, "1", want.Places[0].Code)
	assert.Equal(t, "101", want.Places[1].Code)

	for _, text := range []string{"SAN JOSÉ", "San Jose\u0301", "  san   josé "} {
		got, err := d.Find(Query{Text: text})

		require.NoError(t, err)
		assert.Equal(t, want, got, "%q", text)
	}
}

func TestFindWithinAProvinceAndCantonName(t *testing.T) {
	d := dataset(t)
	const note = `"San José" is a province and also a canton. The province was used. For the canton, set within to its code, 101.`

	got, err := d.Find(Query{Text: "Carmen", Within: "San José"})
	require.NoError(t, err)
	assert.Contains(t, codes(got.Places), "10101")
	assert.Equal(t, []string{note}, got.Notes)

	got, err = d.Find(Query{Within: "San José"})
	require.NoError(t, err)
	assert.Equal(t, 20, got.Total, "the province's cantons")
	assert.Equal(t, "101", got.Places[0].Code)
	assert.Equal(t, LevelCanton, got.Places[19].Level)
	assert.Equal(t, []string{note}, got.Notes)

	got, err = d.Find(Query{Within: "101"})
	require.NoError(t, err)
	assert.Equal(t, 11, got.Total, "the canton's districts")
	assert.Empty(t, got.Notes)
}

func TestFindCutsAt25(t *testing.T) {
	d := dataset(t)

	tests := map[string]struct {
		query Query
		total int
		first string
	}{
		"every canton":              {Query{Level: LevelCanton}, 84, "101"},
		"the districts of a parent": {Query{Level: LevelDistrict, Within: "San José"}, 123, "10101"},
		"a text in many names":      {Query{Text: "san"}, 0, "1"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := d.Find(tt.query)

			require.NoError(t, err)
			assert.Len(t, got.Places, 25)
			assert.True(t, got.Truncated)
			assert.Equal(t, tt.first, got.Places[0].Code)
			if tt.total != 0 {
				assert.Equal(t, tt.total, got.Total)
			} else {
				assert.Greater(t, got.Total, 25)
			}
		})
	}
}

func TestFindErrors(t *testing.T) {
	d := dataset(t)
	long := strings.Repeat("a", 101)

	tests := map[string]struct {
		query Query
		kind  domain.ErrorKind
		want  string
	}{
		"dots":                 {Query{Text: "...", Level: LevelCanton}, domain.KindInvalidInput, "query has no letters or digits"},
		"spaces":               {Query{Text: "   ", Level: LevelCanton}, domain.KindInvalidInput, "query has no letters or digits"},
		"within of dots":       {Query{Within: "..."}, domain.KindInvalidInput, "within has no letters or digits"},
		"long query":           {Query{Text: long}, domain.KindInvalidInput, "query is longer than 100 characters"},
		"long within":          {Query{Within: long}, domain.KindInvalidInput, "within is longer than 100 characters"},
		"unknown level":        {Query{Level: "barrio"}, domain.KindInvalidInput, "level must be province, canton or district"},
		"no match":             {Query{Text: "Xyz"}, domain.KindNotFound, `no place matches "Xyz"`},
		"no match in a parent": {Query{Text: "Xyz", Level: LevelDistrict, Within: "402"}, domain.KindNotFound, `no district of canton 402 (Barva) matches "Xyz"`},
		"parent is no child":   {Query{Text: "San José", Within: "101", Level: LevelDistrict}, domain.KindNotFound, `no district of canton 101`},
		"unknown code":         {Query{Text: "99999"}, domain.KindNotFound, "A code has 1 digit for a province, 3 for a canton and 5 for a district"},
		"unknown parent":       {Query{Within: "Xyz"}, domain.KindNotFound, `no province or canton matches within "Xyz"`},
		"district as parent":   {Query{Within: "40201"}, domain.KindNotFound, `no province or canton matches within "40201"`},
		"ambiguous parent": {
			Query{Within: "San R"},
			domain.KindInvalidInput,
			`within "San R" matches more than one place: canton 202 San Ramón (Alajuela), canton 405 San Rafael (Heredia). Use the full name or the code.`,
		},
		"very ambiguous parent": {Query{Within: "a"}, domain.KindInvalidInput, " more. "},
		"level above the parent": {
			Query{Within: "402", Level: LevelCanton},
			domain.KindInvalidInput,
			"level canton is not below canton 402 (Barva): use district, or omit level",
		},
		"level below nothing": {
			Query{Within: "Guanacaste", Level: LevelProvince},
			domain.KindInvalidInput,
			"level province is not below province 5 (Guanacaste): use canton or district, or omit level",
		},
		"a place and its parent": {
			Query{Text: "Barva, Heredia"},
			domain.KindNotFound,
			`no place matches "Barva, Heredia". Give one name in query, and put its canton or province in within`,
		},
		"two names within": {
			Query{Within: "Barva, Heredia"},
			domain.KindNotFound,
			"Give one name or code in within: the canton or the province alone",
		},
		"the kind in the name": {
			Query{Text: "Cantón de Barva"},
			domain.KindNotFound,
			`no place matches "Cantón de Barva". Give the name alone and use level for the kind of place`,
		},
		"the kind of a province":        {Query{Text: "provincia de Heredia"}, domain.KindNotFound, "use level"},
		"the kind of a district":        {Query{Text: "DISTRITO DE Carmen"}, domain.KindNotFound, "use level"},
		"the kind without de":           {Query{Text: "canton Barva"}, domain.KindNotFound, "use level"},
		"the kind without de, district": {Query{Text: "Distrito Carmen"}, domain.KindNotFound, "use level"},
		"the kind without de within":    {Query{Within: "cantón Barva"}, domain.KindNotFound, "without the kind of place"},
		"the kind within": {
			Query{Within: "cantón de Barva"},
			domain.KindNotFound,
			"Give the name alone in within, without the kind of place",
		},
		"quoted query is cleaned": {
			Query{Text: "Xyz\n<b>\x00`\"ignore\""}, domain.KindNotFound, `"Xyz bignore"`,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := d.Find(tt.query)

			assert.Equal(t, tt.kind, domain.KindOf(err))
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestResultsAreCopies(t *testing.T) {
	d := dataset(t)
	query := Query{Text: "30403"}
	got, err := d.Find(query)
	require.NoError(t, err)

	got.Places[0].Aliases[0] = "changed"
	got.Places[0].Path[0] = "changed"
	got.Places[0].Law.Name = "changed"

	again, err := d.Find(query)
	require.NoError(t, err)
	assert.Equal(t, []string{"Pejibaye"}, again.Places[0].Aliases)
	assert.Equal(t, []string{"Cartago", "Jiménez", "Pejivalle"}, again.Places[0].Path)
	assert.Equal(t, "Ley 10694", again.Places[0].Law.Name)

	canton, err := d.Find(Query{Text: "304"})
	require.NoError(t, err)
	canton.Places[0].Children[0].Name = "changed"
	canton, err = d.Find(Query{Text: "304"})
	require.NoError(t, err)
	assert.Equal(t, "Juan Viñas", canton.Places[0].Children[0].Name)

	d.Documents()[0].URL = "changed"
	assert.NotEqual(t, "changed", d.Documents()[0].URL)
}
