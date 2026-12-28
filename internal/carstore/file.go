package carstore

import (
	_ "embed" // for the go:embed directive
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// startingData is written to the file on the first start.
//
//go:embed starting_cars.json
var startingData []byte

// newFileMode lets only the server's user read and change a file it creates.
const newFileMode fs.FileMode = 0o600

// storage is the JSON file with the cars and the credit.
type storage struct {
	path string
	mode fs.FileMode // kept when a save replaces the file
}

// fileContent is the layout of the file.
type fileContent struct {
	Credit string    `json:"credit"`
	Cars   []fileCar `json:"cars"`
}

type fileCar struct {
	Make  string `json:"make"`
	Model string `json:"model"`
}

// Open returns the service for the cars in the JSON file at path. If the file
// does not exist, Open creates it with made-up cars, but it does not create
// the directory. It never changes an existing file. Only one running program
// may use the file.
func Open(path string) (*Service, error) {
	store := storage{path: path, mode: newFileMode}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data = startingData
		err = store.create(data)
	} else if err == nil {
		var info fs.FileInfo
		if info, err = os.Stat(path); err == nil {
			store.mode = info.Mode().Perm()
		}
	}
	if err != nil {
		return nil, fmt.Errorf("open cars file %q: %w", path, err)
	}

	cars, credit, err := decode(data)
	if err != nil {
		return nil, fmt.Errorf("broken cars file %q: %w", path, err)
	}
	service := &Service{storage: store, credit: credit}
	service.cars.Store(&cars)
	return service, nil
}

// decode reads and checks the content of the file. The cars it returns are
// sorted.
func decode(data []byte) (cars []Car, credit string, err error) {
	// This version of the json package also refuses invalid UTF-8, repeated
	// keys, keys in the wrong case and data after the value.
	var content fileContent
	if err := json.Unmarshal(data, &content, json.RejectUnknownMembers(true)); err != nil {
		return nil, "", fmt.Errorf("read JSON: %w", err)
	}
	if strings.TrimSpace(content.Credit) == "" {
		return nil, "", errors.New("the credit is missing or empty")
	}
	if content.Cars == nil {
		return nil, "", errors.New("the list of cars is missing")
	}

	cars = make([]Car, 0, len(content.Cars))
	seen := make(map[Car]bool, len(content.Cars))
	for i, entry := range content.Cars {
		car, err := cleanCar(Car(entry))
		if err != nil {
			return nil, "", fmt.Errorf("car %d: %w", i+1, err)
		}
		if seen[car] {
			return nil, "", fmt.Errorf("car %d: %q %q is in the list twice", i+1, car.Make, car.Model)
		}
		seen[car] = true
		cars = append(cars, car)
	}
	slices.SortFunc(cars, compareCars)
	return cars, content.Credit, nil
}

// save replaces the file. If it fails, the file is unchanged.
func (s storage) save(cars []Car, credit string) error {
	content := fileContent{Credit: credit, Cars: make([]fileCar, 0, len(cars))}
	for _, car := range cars {
		content.Cars = append(content.Cars, fileCar(car))
	}
	data, err := json.Marshal(content, jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("encode cars: %w", err)
	}

	temp, err := s.writeTemp(append(data, '\n'))
	if err != nil {
		return err
	}
	if err := os.Rename(temp, s.path); err != nil {
		return errors.Join(fmt.Errorf("replace cars file: %w", err), os.Remove(temp))
	}
	return nil
}

// create writes a new file. It fails if the file exists.
func (s storage) create(data []byte) error {
	temp, err := s.writeTemp(data)
	if err != nil {
		return err
	}
	// Unlike a rename, a link never replaces an existing file.
	if err := os.Link(temp, s.path); err != nil {
		return errors.Join(fmt.Errorf("create cars file: %w", err), os.Remove(temp))
	}
	if err := os.Remove(temp); err != nil {
		return fmt.Errorf("remove temporary file: %w", err)
	}
	return nil
}

// writeTemp writes data to a new file beside the cars file and returns its
// path. It leaves no file behind if it fails.
func (s storage) writeTemp(data []byte) (path string, err error) {
	// .gitignore covers this name for the default path.
	file, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create temporary file: %w", err)
	}

	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(s.mode)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return "", errors.Join(fmt.Errorf("write temporary file: %w", err), os.Remove(file.Name()))
	}
	return file.Name(), nil
}
