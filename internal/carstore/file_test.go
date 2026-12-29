package carstore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danishuahmad/car-time-backend/internal/carstore"
)

const fileName = "cars.json"

// emptyStorage returns the path of a file that does not exist yet.
func emptyStorage(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), fileName)
}

// newStorage returns the path of a new file with these cars and testCredit.
func newStorage(t *testing.T, cars ...carstore.Car) string {
	t.Helper()
	list := []map[string]string{}
	for _, car := range cars {
		list = append(list, map[string]string{"make": car.Make, "model": car.Model})
	}
	data, err := json.Marshal(map[string]any{"credit": testCredit, "cars": list})
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, string(data))
}

func open(t *testing.T, path string) *carstore.Service {
	t.Helper()
	store, err := carstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := emptyStorage(t)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// wantOnlyFile checks that no temporary file is left beside the cars file.
func wantOnlyFile(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != fileName {
		t.Errorf("directory has %v, want only %s", entries, fileName)
	}
}

// setMode changes the permissions of path until the test ends.
func setMode(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, info.Mode().Perm()) })
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestFileLayout(t *testing.T) {
	t.Parallel()
	path := emptyStorage(t)
	store := open(t, path)
	wantOnlyFile(t, path)
	for _, car := range startingCars[2:] {
		if err := store.Delete(context.Background(), car); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Add(context.Background(), umlaut); err != nil {
		t.Fatal(err)
	}
	var got any
	if err := json.Unmarshal(readFile(t, path), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"credit": startingCredit,
		"cars": []any{
			map[string]any{"make": "Examplo", "model": "Prototypo"},
			map[string]any{"make": "Examplo", "model": "Samplon"},
			map[string]any{"make": "Müstermobil", "model": "Ärmelix"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("file = %v, want %v", got, want)
	}
	wantOnlyFile(t, path)
}

func TestSaveKeepsFileMode(t *testing.T) {
	t.Parallel()
	path := newStorage(t, samplon)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := open(t, path).Add(context.Background(), umlaut); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("mode after a save = %v, want 0640", got)
	}
}

func TestOpenKeepsExistingFile(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		content string
		want    []carstore.Car
	}{
		"one car":    {`{"credit":"Another made-up credit","cars":[{"make":"Examplo","model":"Samplon"}]}`, []carstore.Car{samplon}},
		"no cars":    {`{"credit":"Another made-up credit","cars":[]}`, nil},
		"whitespace": {`{"cars":[{"model":" Samplon\n","make":"\tExamplo "}],"credit":"Another made-up credit"}`, []carstore.Car{samplon}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, tt.content)
			wantCars(t, open(t, path), testCredit, tt.want...)
			if got := string(readFile(t, path)); got != tt.content {
				t.Errorf("file = %s, want it unchanged: %s", got, tt.content)
			}
			wantOnlyFile(t, path)
		})
	}
}

func TestOpenBrokenFile(t *testing.T) {
	t.Parallel()
	const car = `{"make":"Examplo","model":"Samplon"}`
	withCars := func(cars string) string { return `{"credit":"Another made-up credit","cars":[` + cars + `]}` }
	for name, content := range map[string]string{
		"empty file":               "",
		"malformed JSON":           `{"credit":`,
		"data after the JSON":      withCars(car) + "{}",
		"null":                     "null",
		"list instead of object":   "[]",
		"wrong type":               withCars(`{"make":"Examplo","model":7}`),
		"unknown field":            `{"credit":"Another made-up credit","cars":[],"extra":1}`,
		"unknown field of a car":   withCars(`{"make":"Examplo","model":"Samplon","year":1}`),
		"invalid UTF-8":            withCars(`{"make":"Examplo","model":"Sampl` + "\xff" + `"}`),
		"car without make":         withCars(`{"model":"Samplon"}`),
		"car without model":        withCars(`{"make":"Examplo"}`),
		"empty make":               withCars(`{"make":"","model":"Samplon"}`),
		"model only whitespace":    withCars(`{"make":"Examplo","model":" \t"}`),
		"same car twice":           withCars(car + "," + car),
		"same car with whitespace": withCars(car + `,{"make":" Examplo","model":"Samplon "}`),
		"no credit":                `{"cars":[` + car + `]}`,
		"empty credit":             `{"credit":"","cars":[` + car + `]}`,
		"credit only whitespace":   `{"credit":" \n","cars":[` + car + `]}`,
		"no list of cars":          `{"credit":"Another made-up credit"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, content)
			wantOpenError(t, path)
			if got := string(readFile(t, path)); got != content {
				t.Errorf("file = %q, want it unchanged: %q", got, content)
			}
			wantOnlyFile(t, path)
		})
	}
}

func TestOpenFails(t *testing.T) {
	t.Parallel()
	t.Run("unreadable file", func(t *testing.T) {
		path := newStorage(t, samplon)
		setMode(t, path, 0)
		wantOpenError(t, path)
	})
	t.Run("path is a directory", func(t *testing.T) { wantOpenError(t, t.TempDir()) })
	t.Run("missing directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "missing")
		wantOpenError(t, filepath.Join(dir, fileName))
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat of the directory: error = %v, want it still missing", err)
		}
	})
	t.Run("directory not writable", func(t *testing.T) {
		path := emptyStorage(t)
		setMode(t, filepath.Dir(path), 0o500)
		wantOpenError(t, path)
	})
}

func wantOpenError(t *testing.T, path string) {
	t.Helper()
	store, err := carstore.Open(path)
	if err == nil {
		t.Fatal("Open() succeeded, want an error")
	}
	if store != nil {
		t.Error("Open() returned a service and an error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error %q does not name %s", err, path)
	}
}

func TestFailedSave(t *testing.T) {
	t.Parallel()
	novum := carstore.Car{Make: "Novumo", Model: "Zweito"}
	for name, tt := range map[string]struct {
		change change
		after  []carstore.Car // once saving works again
	}{
		"add":    {add(novum), []carstore.Car{samplon, umlaut, novum}},
		"update": {update(samplon, novum), []carstore.Car{umlaut, novum}},
		"delete": {remove(samplon), []carstore.Car{umlaut}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := newStorage(t, samplon, umlaut)
			before := readFile(t, path)
			store := open(t, path)
			setMode(t, filepath.Dir(path), 0o500)

			err := tt.change(context.Background(), store)
			wantError(t, err, carstore.ErrStorage)
			if errors.Is(err, fs.ErrPermission) {
				t.Error("callers can see the file error behind ErrStorage")
			}
			wantCars(t, store, testCredit, samplon, umlaut)
			wantCars(t, open(t, path), testCredit, samplon, umlaut)
			if got := readFile(t, path); !bytes.Equal(got, before) {
				t.Errorf("file = %s, want it unchanged: %s", got, before)
			}
			wantOnlyFile(t, path)

			if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := tt.change(context.Background(), store); err != nil {
				t.Fatalf("change after the failure: %v", err)
			}
			wantCars(t, open(t, path), testCredit, tt.after...)
		})
	}
}

// Here the temporary file is written, but cannot replace a directory.
func TestFailedReplaceRemovesTemporaryFile(t *testing.T) {
	t.Parallel()
	path := newStorage(t, samplon)
	store := open(t, path)
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	wantError(t, store.Add(context.Background(), umlaut), carstore.ErrStorage)
	wantCars(t, store, testCredit, samplon)
	wantOnlyFile(t, path)
}
