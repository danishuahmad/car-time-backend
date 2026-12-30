package carstore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// newStorage returns the path of a new file with these cars.
func newStorage(t *testing.T, cars ...carstore.Car) string {
	t.Helper()
	list := []map[string]string{}
	for _, car := range cars {
		list = append(list, map[string]string{"make": car.Make, "model": car.Model})
	}
	data, err := json.Marshal(map[string]any{"cars": list})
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
	t.Cleanup(func() {
		if err := os.Chmod(path, info.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestFileLayout(t *testing.T) {
	t.Parallel()
	path := emptyStorage(t)
	store := open(t, path)
	wantOnlyFile(t, path)
	created := carsInFile(t, path)
	if len(created) != len(startingCars) {
		t.Errorf("new file has %d cars, want %d", len(created), len(startingCars))
	}
	for _, car := range startingCars {
		if !slices.Contains(created, car) {
			t.Errorf("new file = %v, want it to contain %v", created, car)
		}
	}

	prototypo := carstore.Car{Make: "Examplo", Model: "Prototypo"}
	for _, car := range startingCars {
		if car == prototypo || car == samplon || car == samplonPlus {
			continue
		}
		if err := store.Delete(context.Background(), car); err != nil {
			t.Fatal(err)
		}
	}
	corolla := carstore.Car{Make: "Toyota", Model: "Corolla"}
	for _, step := range []struct {
		name   string
		change change
		want   []carstore.Car
	}{
		{"delete", remove(samplonPlus), []carstore.Car{prototypo, samplon}},
		{"add", add(umlaut), []carstore.Car{prototypo, samplon, umlaut}},
		{"update", update(prototypo, corolla), []carstore.Car{samplon, umlaut, corolla}},
	} {
		if err := step.change(context.Background(), store); err != nil {
			t.Fatal(err)
		}
		if got := carsInFile(t, path); !slices.Equal(got, step.want) {
			t.Errorf("file after %s = %v, want %v", step.name, got, step.want)
		}
		wantCars(t, open(t, path), step.want...)
		wantOnlyFile(t, path)
	}
}

// carsInFile returns the cars in the file, in the file's order. It checks that
// the file and each car in it have no other fields.
func carsInFile(t *testing.T, path string) []carstore.Car {
	t.Helper()
	var content map[string][]map[string]string
	if err := json.Unmarshal(readFile(t, path), &content); err != nil {
		t.Fatal(err)
	}
	if list, ok := content["cars"]; !ok || list == nil || len(content) != 1 {
		t.Errorf("file = %v, want only a list of cars", content)
	}
	var cars []carstore.Car
	for _, entry := range content["cars"] {
		car := carstore.Car{Make: entry["make"], Model: entry["model"]}
		if want := map[string]string{"make": car.Make, "model": car.Model}; !maps.Equal(entry, want) {
			t.Errorf("car in the file = %v, want only make and model", entry)
		}
		cars = append(cars, car)
	}
	return cars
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
		"one car":    {`{"cars":[{"make":"Examplo","model":"Samplon"}]}`, []carstore.Car{samplon}},
		"no cars":    {`{"cars":[]}`, nil},
		"whitespace": {`{"cars":[{"model":" Samplon\n","make":"\tExamplo "}]}`, []carstore.Car{samplon}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, tt.content)
			wantCars(t, open(t, path), tt.want...)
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
	withCars := func(cars string) string { return `{"cars":[` + cars + `]}` }
	const credit = `unknown object member name "credit"`
	// The error must show the fault of the case, so that no file is refused
	// for another reason.
	for name, tt := range map[string]struct{ content, want string }{
		"empty file":               {"", "unexpected EOF"},
		"malformed JSON":           {`{"cars":`, "unexpected EOF"},
		"data after the JSON":      {withCars(car) + "{}", "after top-level value"},
		"null":                     {"null", "the list of cars is missing"},
		"list instead of object":   {"[]", "unmarshal JSON array"},
		"wrong type":               {withCars(`{"make":"Examplo","model":7}`), `"/cars/0/model"`},
		"unknown field":            {`{"cars":[],"extra":1}`, `unknown object member name "extra"`},
		"unknown field of a car":   {withCars(`{"make":"Examplo","model":"Samplon","year":1}`), `unknown object member name "year"`},
		"invalid UTF-8":            {withCars(`{"make":"Examplo","model":"Sampl` + "\xff" + `"}`), "invalid UTF-8"},
		"car without make":         {withCars(`{"model":"Samplon"}`), "car 1: invalid name: the make is empty"},
		"car without model":        {withCars(`{"make":"Examplo"}`), "car 1: invalid name: the model is empty"},
		"empty make":               {withCars(`{"make":"","model":"Samplon"}`), "car 1: invalid name: the make is empty"},
		"model only whitespace":    {withCars(`{"make":"Examplo","model":" \t"}`), "car 1: invalid name: the model is empty"},
		"same car twice":           {withCars(car + "," + car), "car 2: "},
		"same car with whitespace": {withCars(car + `,{"make":" Examplo","model":"Samplon "}`), "car 2: "},
		"credit":                   {`{"credit":"Another made-up credit","cars":[` + car + `]}`, credit},
		"empty credit":             {`{"credit":"","cars":[` + car + `]}`, credit},
		"credit only whitespace":   {`{"credit":" \n","cars":[` + car + `]}`, credit},
		"credit after the cars":    {`{"cars":[` + car + `],"credit":"Another made-up credit"}`, credit},
		"no list of cars":          {`{}`, "the list of cars is missing"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, tt.content)
			wantOpenError(t, path, tt.want)
			if got := string(readFile(t, path)); got != tt.content {
				t.Errorf("file = %q, want it unchanged: %q", got, tt.content)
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

// wantOpenError checks that Open fails with an error that names the path and
// contains the parts.
func wantOpenError(t *testing.T, path string, parts ...string) {
	t.Helper()
	store, err := carstore.Open(path)
	if err == nil {
		t.Fatal("Open() succeeded, want an error")
	}
	if store != nil {
		t.Error("Open() returned a service and an error")
	}
	for _, part := range append(parts, path) {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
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
			wantCars(t, store, samplon, umlaut)
			wantCars(t, open(t, path), samplon, umlaut)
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
			wantCars(t, open(t, path), tt.after...)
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
	wantCars(t, store, samplon)
	wantOnlyFile(t, path)
}
