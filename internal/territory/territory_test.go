package territory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

func dataset(t *testing.T) *Dataset {
	t.Helper()
	d, err := Load()
	require.NoError(t, err)
	return d
}

func TestEmbeddedData(t *testing.T) {
	d := dataset(t)

	counts := map[Level]int{}
	codes := map[string]bool{}
	digits := map[Level]int{LevelProvince: 1, LevelCanton: 3, LevelDistrict: 5}
	laws := map[string]string{}
	for _, e := range d.entries {
		p := e.place
		counts[p.Level]++
		assert.False(t, codes[p.Code], "code %s is there twice", p.Code)
		codes[p.Code] = true
		assert.Regexp(t, `^\d+$`, p.Code)
		assert.Len(t, p.Code, digits[p.Level], p.Code)
		assert.NotEmpty(t, p.Name, p.Code)
		assert.Len(t, p.Path, int(len(p.Code)/2+1), p.Code)
		if p.Law != nil {
			laws[p.Code+" "+p.Name] = p.Law.Name
		}
	}

	assert.Equal(t, map[Level]int{LevelProvince: 7, LevelCanton: 84, LevelDistrict: 494}, counts)
	assert.Equal(t, map[string]string{
		"50405 Pijije":    "Ley 10688",
		"60310 Cabagra":   "Ley 10709",
		"30403 Pejivalle": "Ley 10694",
	}, laws)
}

// A Roman numeral keeps its capitals.
func TestRomanNumeralName(t *testing.T) {
	got, err := dataset(t).Find(Query{Text: "11304"})

	require.NoError(t, err)
	assert.Equal(t, "León XIII", got.Places[0].Name)
}

func TestAliases(t *testing.T) {
	d := dataset(t)

	aliases := map[string][]string{}
	for _, e := range d.entries {
		if e.place.Aliases != nil {
			aliases[e.place.Code+" "+e.place.Name] = e.place.Aliases
		}
	}

	assert.Equal(t, map[string][]string{
		"21009 La Palmeira": {"La Palmera"},
		"30403 Pejivalle":   {"Pejibaye"},
		"30512 Chirripó":    {"El Chirripó"},
		"40504 Ángeles":     {"Los Ángeles"},
		"50202 La Mansión":  {"Mansión"},
	}, aliases)
}

func TestDocuments(t *testing.T) {
	docs := dataset(t).Documents()

	require.Len(t, docs, 2)
	for _, doc := range docs {
		assert.NotEmpty(t, doc.Title)
		assert.Regexp(t, `^https://www\.imprentanacional\.go\.cr/.+\.pdf$`, doc.URL)
		assert.Regexp(t, `^[0-9a-f]{64}$`, doc.SHA256)
	}
	assert.Equal(t, "2025-01-28", docs[0].Published.String())
	assert.Equal(t, "2025-05-30", docs[1].Published.String())
}

func TestSource(t *testing.T) {
	asOf := domain.Date{Year: 2025, Month: time.May, Day: 30}

	assert.Equal(t, domain.Source{
		Name: "Imprenta Nacional, La Gaceta",
		Reference: "Decreto Ejecutivo 44882-MGP, División Territorial Administrativa de la República 2025, " +
			"with the laws published through 2025-05-30",
		URL:         "https://www.imprentanacional.go.cr/pub/2025/01/28/ALCA12_28_01_2025.pdf",
		AsOf:        &asOf,
		RetrievedAt: time.Date(2026, time.December, 25, 0, 0, 0, 0, domain.Location()),
	}, dataset(t).Source())
}

func TestLoadRejectsBadData(t *testing.T) {
	const docs = `"checked":{"date":"2026-12-25"},"documents":[{"title":"T","published":"2025-01-28"}]`

	tests := map[string]string{
		"not JSON":       `{`,
		"no documents":   `{"checked":{"date":"2026-12-25"},"places":[{"code":"1","name":"A"}]}`,
		"no places":      `{` + docs + `}`,
		"bad code":       `{` + docs + `,"places":[{"code":"12","name":"A"}]}`,
		"no parent":      `{` + docs + `,"places":[{"code":"101","name":"A"}]}`,
		"repeated code":  `{` + docs + `,"places":[{"code":"1","name":"A"},{"code":"1","name":"B"}]}`,
		"wrong order":    `{` + docs + `,"places":[{"code":"2","name":"B"},{"code":"1","name":"A"}]}`,
		"a moved line":   `{` + docs + `,"places":[{"code":"1","name":"A"},{"code":"102","name":"C"},{"code":"101","name":"B"}]}`,
		"an unknown key": `{` + docs + `,"places":[{"code":"1","nombre":"A"}]}`,
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := load([]byte(data))

			assert.Error(t, err)
		})
	}
}
