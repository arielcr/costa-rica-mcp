package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func TestParseDecree(t *testing.T) {
	text, err := os.ReadFile("testdata/decree-excerpt.txt")
	require.NoError(t, err)

	places, err := parseDecree(string(text))
	require.NoError(t, err)

	names := map[string]string{}
	var barva []string
	for _, p := range places {
		names[p.Code] = p.Name
		if len(p.Code) == 5 && strings.HasPrefix(p.Code, "402") {
			barva = append(barva, p.Name)
		}
	}

	assert.Equal(t, []string{
		"Barva", "San Pedro", "San Pablo", "San Roque", "Santa Lucía", "San José de la Montaña", "Puente Salas",
	}, barva)
	assert.Equal(t, "Alajuela", names["2"])
	assert.Equal(t, "Heredia", names["4"])
	assert.Equal(t, "Barva", names["402"])
	assert.Equal(t, "San José", names["20506"], "the line with a stray colon")
	assert.NotContains(t, names, "20306", "a vacant code is no district")
	assert.Equal(t, "Puente de Piedra", names["20307"])
}

func TestParseDecreeStopsOnTheUnexpected(t *testing.T) {
	const start, end = "N° 44882\n", "( D44882- )\n"
	const province = "PROVINCIA DE HEREDIA\n"
	const laws = "Leyes y decretos de creación y modificaciones:\n"
	const head = province + "CANTÓN 402: BARVA\n\n" + laws

	tests := map[string]struct{ text, want string }{
		"no start":                 {head + end, "start"},
		"no end":                   {start + head, "end"},
		"canton without a colon":   {start + "PROVINCIA DE HEREDIA\nCANTÓN 402 BARVA\n" + end, "canton"},
		"canton before a province": {start + "CANTÓN 402: BARVA\n" + end, "province"},
		"province digit changes":   {start + head + "CANTÓN 503: SANTA CRUZ\n" + laws + end, "province"},
		"province without cantons": {start + province + end, "expected a canton"},
		"wrapped province name":    {start + "PROVINCIA DE SAN\n   JOSÉ\nCANTÓN 101: SAN JOSÉ\n" + laws + end, "expected a canton"},
		"wrapped canton name":      {start + province + "CANTÓN 402: PÉREZ\n\n   ZELEDÓN\n" + laws + end, "expected the laws"},
		"district without a colon": {start + head + "402 01 BARVA 0,84 km2.\n" + end, "district"},
		"district of another":      {start + head + "403 01 BARVA: 0,84 km2.\n" + end, "canton 402"},
		"skipped district":         {start + head + "402 02 SAN PEDRO: 2 km2.\n" + end, "40201"},
		"odd name":                 {start + head + "402 01 BARVA (NORTE): 1 km2.\n" + end, "name"},
		"repeated code":            {start + head + "CANTÓN 402: BARVA\n" + laws + end, "twice"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseDecree(tt.text)

			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestProperCase(t *testing.T) {
	tests := map[string]string{
		"CARMEN":                    "Carmen",
		"SAN FRANCISCO DE DOS RÍOS": "San Francisco de Dos Ríos",
		"LA MANSIÓN":                "La Mansión",
		"SAN ISIDRO DE EL GENERAL":  "San Isidro de El General",
		"VALLE LA ESTRELLA":         "Valle La Estrella",
		"LEÓN XIII":                 "León XIII",
		"ÁNGELES":                   "Ángeles",
		"SAN JOSÉ o PIZOTE":         "San José o Pizote",
		"  PUENTE   DE  PIEDRA ":    "Puente de Piedra",
	}
	for in, want := range tests {
		assert.Equal(t, want, properCase(in), in)
	}
}

func TestAmend(t *testing.T) {
	base := []place{{Code: "3", Name: "Cartago"}, {Code: "304", Name: "Jiménez"}, {Code: "30403", Name: "Pejibaye"}}
	published := domain.Date{Year: 2025, Month: time.May, Day: 30}
	l := law{Name: "Ley 1", Published: published, URL: documents[1].URL}
	added := map[string]string{"30404": "X"}

	t.Run("adds, renames and gives aliases", func(t *testing.T) {
		got, err := amend(base, amendments{
			Laws: []amendment{
				{law: l, Add: map[string]string{"30404": "La Victoria"}},
				{law: l, Rename: map[string]string{"30403": "Pejivalle"}},
			},
			Aliases: map[string][]string{"30403": {"Pejibaye"}},
		})

		require.NoError(t, err)
		assert.Equal(t, []place{
			{Code: "3", Name: "Cartago"},
			{Code: "304", Name: "Jiménez"},
			{Code: "30403", Name: "Pejivalle", Aliases: []string{"Pejibaye"}, Law: &l},
			{Code: "30404", Name: "La Victoria", Law: &l},
		}, got)
		assert.Equal(t, "Pejibaye", base[2].Name, "the input is not changed")
	})

	tests := map[string]amendments{
		"adds a code that exists":    {Laws: []amendment{{law: l, Add: map[string]string{"30403": "X"}}}},
		"adds under no canton":       {Laws: []amendment{{law: l, Add: map[string]string{"39901": "X"}}}},
		"renames a missing code":     {Laws: []amendment{{law: l, Rename: map[string]string{"30499": "X"}}}},
		"aliases a missing code":     {Aliases: map[string][]string{"30499": {"X"}}},
		"adds without a name":        {Laws: []amendment{{law: l, Add: map[string]string{"30404": ""}}}},
		"adds what is no district":   {Laws: []amendment{{law: l, Add: map[string]string{"305": "X"}}}},
		"a law without a name":       {Laws: []amendment{{law: law{Published: published, URL: l.URL}, Add: added}}},
		"a law without a date":       {Laws: []amendment{{law: law{Name: "Ley 2", URL: l.URL}, Add: added}}},
		"a law without a URL":        {Laws: []amendment{{law: law{Name: "Ley 2", Published: published}, Add: added}}},
		"a law from another gazette": {Laws: []amendment{{law: law{Name: "Ley 2", Published: published, URL: "https://example.com/a.pdf"}, Add: added}}},
	}
	for name, a := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := amend(base, a)

			assert.Error(t, err)
		})
	}
}

func TestReadAmendments(t *testing.T) {
	a, err := readAmendments(amendmentsJSON)

	require.NoError(t, err)
	assert.Len(t, a.Laws, 3)
	assert.Len(t, a.Aliases, 5)
	assert.Equal(t, "2026-12-25", a.Checked.Date.String())

	_, err = readAmendments([]byte(`{"laws": [{"renmae": {}}]}`))
	assert.ErrorContains(t, err, "renmae", "a typo must not drop a change")
}
