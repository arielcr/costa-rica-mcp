package domain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A binary float can't hold most decimal amounts, so no code under internal/
// may use one, tests included.
func TestNoFloats(t *testing.T) {
	files := 0
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files++
		// Identifiers only: a comment or a string holds no value.
		ast.Inspect(file, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			// The prefix covers every constructor of decimal that takes a float.
			if id.Name == "float32" || id.Name == "float64" || id.Name == "InexactFloat64" ||
				strings.HasPrefix(id.Name, "NewFromFloat") {
				assert.Failf(t, "binary float", "%s: %s", fset.Position(id.Pos()), id.Name)
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, files, "found no Go files to check")
}
