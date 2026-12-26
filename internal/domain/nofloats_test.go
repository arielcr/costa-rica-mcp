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
		// Code only: a comment or a string holds no value.
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				if isFloatName(n.Name) {
					assert.Failf(t, "binary float", "%s: %s", fset.Position(n.Pos()), n.Name)
				}
			// A literal such as 451.81 is a float that names no type.
			case *ast.BasicLit:
				if n.Kind == token.FLOAT {
					assert.Failf(t, "binary float", "%s: %s", fset.Position(n.Pos()), n.Value)
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, files, "found no Go files to check")
}

// isFloatName reports whether an identifier is a float type, or a function or
// method that takes or gives one.
func isFloatName(name string) bool {
	switch name {
	case "float32", "float64", "ParseFloat", "Float64", "InexactFloat64":
		return true
	}
	// The prefix covers every constructor of decimal that takes a float.
	return strings.HasPrefix(name, "NewFromFloat")
}
