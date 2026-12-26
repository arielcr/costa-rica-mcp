// Package territory searches the territorial division of Costa Rica: its
// provinces, cantons and districts, as the official decree and the later laws
// name them.
package territory

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

// Built by scripts/territory with "make data".
//
//go:embed data/territory.json
var embedded []byte

// Level is the kind of a place.
type Level string

// The levels, from the widest to the narrowest.
const (
	LevelProvince Level = "province"
	LevelCanton   Level = "canton"
	LevelDistrict Level = "district"
)

// Place is a province, a canton or a district.
type Place struct {
	Level    Level    `json:"level"`
	Code     string   `json:"code"` // 1, 3 or 5 digits
	Name     string   `json:"name"` // the official name
	Aliases  []string `json:"aliases,omitempty"`
	Path     []string `json:"path"`               // names from the province down to this place
	Children []Ref    `json:"children,omitempty"` // the cantons of a province, the districts of a canton
	Law      *Law     `json:"law,omitempty"`      // the law that created or renamed it, if any
}

// Ref points to a place inside another one.
type Ref struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Law is a law later than the decree.
type Law struct {
	Name      string      `json:"name"`
	Published domain.Date `json:"published"`
	URL       string      `json:"url"`
}

// Document is an official publication that the data comes from.
type Document struct {
	Title     string      `json:"title"`
	Published domain.Date `json:"published"`
	URL       string      `json:"url"`
	SHA256    string      `json:"sha256"`
}

// Dataset is the territorial division, ready to be searched.
type Dataset struct {
	entries   []entry // by level, then code: the order of every result
	documents []Document
	checked   domain.Date // when someone last looked for later laws
}

type entry struct {
	place Place
	keys  []string // what an exact match can be, normalized
}

// Load reads the embedded data.
func Load() (*Dataset, error) {
	d, err := load(embedded)
	if err != nil {
		return nil, fmt.Errorf("load the territorial division: %w", err)
	}
	return d, nil
}

func load(data []byte) (*Dataset, error) {
	var file struct {
		Checked struct {
			Date    domain.Date `json:"date"`
			Against string      `json:"against"`
		} `json:"checked"`
		Documents []Document `json:"documents"`
		Places    []struct {
			Code    string   `json:"code"`
			Name    string   `json:"name"`
			Aliases []string `json:"aliases"`
			Law     *Law     `json:"law"`
		} `json:"places"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}
	if len(file.Documents) == 0 || len(file.Places) == 0 {
		return nil, errors.New("no documents or no places")
	}

	places := map[string]*Place{}
	var previous string
	for _, p := range file.Places {
		place := &Place{Code: p.Code, Name: p.Name, Aliases: p.Aliases, Law: p.Law}
		var parent string
		switch len(p.Code) {
		case 1:
			place.Level = LevelProvince
		case 3:
			place.Level, parent = LevelCanton, p.Code[:1]
		case 5:
			place.Level, parent = LevelDistrict, p.Code[:3]
		default:
			return nil, fmt.Errorf("code %q has a wrong length", p.Code)
		}
		// Children are listed as they are read, so a moved line would reorder
		// them. It also puts a parent before its children.
		if p.Code <= previous {
			return nil, fmt.Errorf("code %s is out of order or there twice", p.Code)
		}
		previous = p.Code
		if parent != "" {
			up := places[parent]
			if up == nil {
				return nil, fmt.Errorf("code %s has no parent before it", p.Code)
			}
			up.Children = append(up.Children, Ref{Code: p.Code, Name: p.Name})
			place.Path = slices.Clone(up.Path)
		}
		place.Path = append(place.Path, p.Name)
		places[p.Code] = place
	}

	d := &Dataset{documents: file.Documents, checked: file.Checked.Date}
	for _, p := range places {
		e := entry{place: *p}
		for _, name := range append([]string{p.Name}, p.Aliases...) {
			key := normalize(name)
			e.keys = append(e.keys, key)
			// "Guadalupe o Arenilla" is two names, and either one is enough.
			if first, second, ok := strings.Cut(key, " o "); ok {
				e.keys = append(e.keys, first, second)
			}
		}
		d.entries = append(d.entries, e)
	}
	slices.SortFunc(d.entries, func(a, b entry) int {
		return cmp.Or(
			cmp.Compare(len(a.place.Code), len(b.place.Code)),
			strings.Compare(a.place.Code, b.place.Code),
		)
	})
	return d, nil
}

// Source says where the data comes from.
func (d *Dataset) Source() domain.Source {
	latest := slices.MaxFunc(d.documents, func(a, b Document) int {
		return a.Published.Compare(b.Published)
	}).Published
	decree := d.documents[0]
	return domain.Source{
		Name:        "Imprenta Nacional, La Gaceta",
		Reference:   fmt.Sprintf("%s, with the laws published through %s", decree.Title, latest),
		URL:         decree.URL,
		AsOf:        &latest,
		RetrievedAt: time.Date(d.checked.Year, d.checked.Month, d.checked.Day, 0, 0, 0, 0, domain.Location()),
	}
}

// Documents returns the publications that the data comes from, the decree
// first.
func (d *Dataset) Documents() []Document {
	return slices.Clone(d.documents)
}

// clone returns a copy that shares no memory with the dataset.
func (p Place) clone() Place {
	p.Aliases = slices.Clone(p.Aliases)
	p.Path = slices.Clone(p.Path)
	p.Children = slices.Clone(p.Children)
	if p.Law != nil {
		law := *p.Law
		p.Law = &law
	}
	return p
}
