package carstore_test

import (
	"bytes"
	"go/ast"
	"go/doc"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestExportedNames keeps the storage replaceable: only Open may show that
// the cars are in a JSON file.
func TestExportedNames(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range goFiles(t, ".") {
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	pkg, err := doc.NewFromFiles(fset, files, "carstore")
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	check := func(name, comment string, decl ast.Node) {
		got = append(got, name)
		var code bytes.Buffer
		if err := format.Node(&code, fset, decl); err != nil {
			t.Fatal(err)
		}
		if text := comment + code.String(); name != "Open" && regexp.MustCompile(`(?i)json|file`).MatchString(text) {
			t.Errorf("%s mentions the JSON storage:\n%s", name, text)
		}
	}
	values := func(list []*doc.Value) {
		for _, value := range list {
			for _, name := range value.Names {
				check(name, value.Doc, value.Decl)
			}
		}
	}
	funcs := func(prefix string, list []*doc.Func) {
		for _, f := range list {
			check(prefix+f.Name, f.Doc, f.Decl)
		}
	}
	values(pkg.Consts)
	values(pkg.Vars)
	funcs("", pkg.Funcs)
	for _, typ := range pkg.Types {
		check(typ.Name, typ.Doc, typ.Decl)
		values(typ.Consts)
		values(typ.Vars)
		funcs("", typ.Funcs)
		funcs(typ.Name+".", typ.Methods)
	}
	slices.Sort(got)
	want := []string{
		"Car", "ErrAlreadyExists", "ErrInvalidName", "ErrNotFound", "ErrStorage", "Open", "Query", "Result",
		"Service", "Service.Add", "Service.Delete", "Service.Get", "Service.Update",
	}
	if !slices.Equal(got, want) {
		t.Errorf("exported names = %q\nwant %q", got, want)
	}
}

func TestOnlyStartupKnowsStorage(t *testing.T) {
	t.Parallel()
	const root = "../.."
	storage := regexp.MustCompile(`carstore\.Open|CarsFile|CARS_FILE|cars\.json`)
	var got []string
	for _, name := range goFiles(t, root) {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		path, err := filepath.Rel(root, name)
		if err != nil {
			t.Fatal(err)
		}
		if path = filepath.ToSlash(path); !strings.HasPrefix(path, "internal/carstore/") && storage.Match(data) {
			got = append(got, path)
		}
	}
	if want := []string{"cmd/api/main.go", "internal/config/config.go"}; !slices.Equal(got, want) {
		t.Errorf("files that refer to the JSON storage = %q, want %q", got, want)
	}
}

// goFiles returns the non-test Go files below dir.
func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != dir && strings.HasPrefix(entry.Name(), ".") {
			return filepath.SkipDir // tools' folders, such as .git
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			names = append(names, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}
