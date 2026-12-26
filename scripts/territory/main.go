// Command territory builds internal/territory/data/territory.json from the
// official territorial division. Run it with "make data", from the root of the
// repository, when a law changes a province, canton or district.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
)

const output = "internal/territory/data/territory.json"

// document is an official publication that the data comes from.
type document struct {
	Title     string      `json:"title"`
	Published domain.Date `json:"published"`
	URL       string      `json:"url"`
	SHA256    string      `json:"sha256"`
}

// The decree comes first. The other one is only checked: its laws are typed by
// hand in amendments.json.
var documents = []document{
	{
		Title:     "Decreto Ejecutivo 44882-MGP, División Territorial Administrativa de la República 2025",
		Published: domain.Date{Year: 2025, Month: time.January, Day: 28},
		URL:       "https://www.imprentanacional.go.cr/pub/2025/01/28/ALCA12_28_01_2025.pdf",
		SHA256:    "99242d20b0b66282b3e097008464a86c6c3838304fefad166ca558759965aff6",
	},
	{
		Title:     "Alcance 69 a La Gaceta 98",
		Published: domain.Date{Year: 2025, Month: time.May, Day: 30},
		URL:       "https://www.imprentanacional.go.cr/pub/2025/05/30/ALCA69_30_05_2025.pdf",
		SHA256:    "d986c5b6b61246a89bb9a32be2053ac66e134ccce10d59d65bbdf81221b8bd5c",
	},
}

type check struct {
	Date    domain.Date `json:"date"`
	Against string      `json:"against"`
}

type law struct {
	Name      string      `json:"name"`
	Published domain.Date `json:"published"`
	URL       string      `json:"url"`
}

// amendment is a law later than the decree, with its changes by code.
type amendment struct {
	law
	Add    map[string]string `json:"add"`
	Rename map[string]string `json:"rename"`
}

type amendments struct {
	Checked check               `json:"checked"`
	Laws    []amendment         `json:"laws"`
	Aliases map[string][]string `json:"aliases"`
}

//go:embed amendments.json
var amendmentsJSON []byte

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "territory:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// Checked first, so that nothing is downloaded in vain.
	if _, err := exec.LookPath("pdftotext"); err != nil {
		return errors.New("pdftotext not found: install poppler (macOS: brew install poppler; Debian or Ubuntu: apt install poppler-utils)")
	}
	a, err := readAmendments(amendmentsJSON)
	if err != nil {
		return fmt.Errorf("amendments.json: %w", err)
	}

	dir, err := os.MkdirTemp("", "territory-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	paths := make([]string, len(documents))
	for i, doc := range documents {
		paths[i] = filepath.Join(dir, fmt.Sprintf("%d.pdf", i))
		if err := download(ctx, doc, paths[i]); err != nil {
			return fmt.Errorf("%s: %w", doc.URL, err)
		}
	}

	text, err := exec.CommandContext(ctx, "pdftotext", "-layout", paths[0], "-").Output() // #nosec G204 -- the path is a file this program just wrote
	if err != nil {
		return fmt.Errorf("pdftotext: %w", err)
	}
	places, err := parseDecree(string(text))
	if err != nil {
		return err
	}
	if err := checkCounts(places); err != nil {
		return err
	}
	places, err = amend(places, a)
	if err != nil {
		return err
	}

	data, err := render(a.Checked, documents, places)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o750); err != nil {
		return err
	}
	return os.WriteFile(output, data, 0o644) // #nosec G306 -- public data in a source file
}

// download writes the document to path and fails unless it is byte for byte the
// one this program was written for.
func download(ctx context.Context, doc document, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, doc.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}

	f, err := os.Create(path) // #nosec G304 -- a path inside our temporary directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hash), resp.Body); err != nil {
		return err
	}
	if sum := hex.EncodeToString(hash.Sum(nil)); sum != doc.SHA256 {
		return fmt.Errorf("SHA-256 is %s, expected %s", sum, doc.SHA256)
	}
	return f.Close()
}

func readAmendments(data []byte) (amendments, error) {
	var a amendments
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a typo must not drop a change
	err := dec.Decode(&a)
	return a, err
}

// checkCounts compares the decree with the totals it is known to have.
func checkCounts(places []place) error {
	byLength := map[int]int{}
	for _, p := range places {
		byLength[len(p.Code)]++
	}
	if byLength[1] != 7 || byLength[3] != 84 || byLength[5] != 492 {
		return fmt.Errorf("the decree has %d provinces, %d cantons and %d districts, expected 7, 84 and 492",
			byLength[1], byLength[3], byLength[5])
	}
	return nil
}

// amend returns the places with the later laws and the aliases applied, in the
// order of their codes.
func amend(places []place, a amendments) ([]place, error) {
	byCode := map[string]place{}
	for _, p := range places {
		byCode[p.Code] = p
	}

	for _, l := range a.Laws {
		// Source dates the data with the documents, so a law must come from one
		// of them: a new gazette is added there first.
		sourced := slices.ContainsFunc(documents, func(d document) bool { return d.URL == l.URL })
		if l.Name == "" || l.Published == (domain.Date{}) || !sourced {
			return nil, fmt.Errorf("law %q: needs a name, a publication date and the URL of a source document", l.Name)
		}
		for code, name := range l.Add {
			_, exists := byCode[code]
			_, hasCanton := byCode[code[:min(3, len(code))]]
			if exists || !hasCanton || len(code) != 5 || name == "" {
				return nil, fmt.Errorf("%s: can't add district %q with name %q", l.Name, code, name)
			}
			byCode[code] = place{Code: code, Name: name, Law: &l.law}
		}
		for code, name := range l.Rename {
			p, exists := byCode[code]
			if !exists || name == "" {
				return nil, fmt.Errorf("%s: can't rename %q to %q", l.Name, code, name)
			}
			p.Name, p.Law = name, &l.law
			byCode[code] = p
		}
	}
	for code, aliases := range a.Aliases {
		p, exists := byCode[code]
		if !exists {
			return nil, fmt.Errorf("aliases of %q: no such code", code)
		}
		p.Aliases = aliases
		byCode[code] = p
	}

	return slices.SortedFunc(maps.Values(byCode), func(x, y place) int {
		return strings.Compare(x.Code, y.Code)
	}), nil
}

// render writes the file with one document and one place per line, so that a
// change in a law reads well in a diff.
func render(c check, docs []document, places []place) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)

	// value writes v on the current line.
	value := func(v any) error {
		if err := enc.Encode(v); err != nil {
			return err
		}
		b.Truncate(b.Len() - 1) // the new line that Encode adds
		return nil
	}

	b.WriteString("{\n  \"checked\": ")
	if err := value(c); err != nil {
		return nil, err
	}
	b.WriteString(",\n  \"documents\": [")
	for i, d := range docs {
		b.WriteString(separator(i))
		if err := value(d); err != nil {
			return nil, err
		}
	}
	b.WriteString("\n  ],\n  \"places\": [")
	for i, p := range places {
		b.WriteString(separator(i))
		if err := value(p); err != nil {
			return nil, err
		}
	}
	b.WriteString("\n  ]\n}\n")
	return b.Bytes(), nil
}

// separator returns what goes before the element i of a list.
func separator(i int) string {
	if i == 0 {
		return "\n    "
	}
	return ",\n    "
}
