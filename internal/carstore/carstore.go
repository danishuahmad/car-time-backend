// Package carstore is the one place that gets, adds, updates and deletes cars.
// Its callers do not depend on how the cars are stored.
package carstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// Errors that callers can check for with errors.Is.
var (
	ErrNotFound      = errors.New("car not found")
	ErrAlreadyExists = errors.New("car already exists")
	ErrInvalidName   = errors.New("invalid name")
	// ErrStorage means that the stored cars could not be read or changed. Its
	// details are only in the error text.
	ErrStorage = errors.New("car storage failed")
)

// Car is one distinct make and model. Names that differ in upper or lower case
// belong to different cars.
type Car struct {
	Make  string
	Model string
}

// Query selects cars. Surrounding whitespace is ignored, and an empty value
// matches every car.
type Query struct {
	// Make matches the whole make, ignoring case.
	Make string
	// Model matches the start of the model name, ignoring case.
	Model string
}

// Result is the answer to a Query.
type Result struct {
	// Cars is empty, not nil, if no car matches.
	Cars []Car
	// Credit says where the data comes from and which licence applies.
	Credit string
}

// Service holds the cars. Create it with Open. It is safe for concurrent use.
//
// Its methods return ctx's error if ctx is cancelled before they finish their
// work. A change that returns an error has changed nothing.
type Service struct {
	storage storage
	credit  string

	changing sync.Mutex // held for a whole change, including the save
	// cars is sorted. The slice it points to is never modified, only replaced,
	// so Get needs no lock and does not wait for a save.
	cars atomic.Pointer[[]Car]
}

// Get returns all cars that match the query, sorted by make, then model.
// Sorting compares lower-cased names by code point and breaks ties by the
// original spelling. The credit is set even if no car matches.
func (s *Service) Get(ctx context.Context, query Query) (Result, error) {
	wantMake := foldCase(strings.TrimSpace(query.Make))
	wantModel := foldCase(strings.TrimSpace(query.Model))
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("get cars: %w", err)
	}
	result := Result{Cars: []Car{}, Credit: s.credit}
	for _, car := range *s.cars.Load() {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("get cars: %w", err)
		}
		if wantMake != "" && foldCase(car.Make) != wantMake {
			continue
		}
		if !strings.HasPrefix(foldCase(car.Model), wantModel) {
			continue
		}
		result.Cars = append(result.Cars, car)
	}
	return result, nil
}

// Add stores a new car, without whitespace around its names. It returns
// ErrInvalidName if a name is empty or not valid UTF-8, ErrAlreadyExists if
// the car is already stored, and ErrStorage if it cannot be saved.
func (s *Service) Add(ctx context.Context, car Car) error {
	err := s.change(ctx, func(cars []Car) ([]Car, error) {
		car, err := cleanCar(car)
		if err != nil {
			return nil, err
		}
		if slices.Contains(cars, car) {
			return nil, ErrAlreadyExists
		}
		return append(cars, car), nil
	})
	if err != nil {
		return fmt.Errorf("add car %q %q: %w", car.Make, car.Model, err)
	}
	return nil
}

// Update replaces the car current with updated. It finds current by its exact
// names, apart from surrounding whitespace, and returns ErrNotFound if there
// is no such car. For updated, it returns the same errors as Add, but a car
// may be updated to its own values.
func (s *Service) Update(ctx context.Context, current, updated Car) error {
	err := s.change(ctx, func(cars []Car) ([]Car, error) {
		i := slices.Index(cars, trimCar(current))
		if i < 0 {
			return nil, ErrNotFound
		}
		updated, err := cleanCar(updated)
		if err != nil {
			return nil, err
		}
		if j := slices.Index(cars, updated); j >= 0 && j != i {
			return nil, ErrAlreadyExists
		}
		cars[i] = updated
		return cars, nil
	})
	if err != nil {
		return fmt.Errorf("update car %q %q to %q %q: %w",
			current.Make, current.Model, updated.Make, updated.Model, err)
	}
	return nil
}

// Delete removes a car. It finds the car by its exact names, apart from
// surrounding whitespace, and returns ErrNotFound if there is no such car, and
// ErrStorage if the change cannot be saved.
func (s *Service) Delete(ctx context.Context, car Car) error {
	err := s.change(ctx, func(cars []Car) ([]Car, error) {
		i := slices.Index(cars, trimCar(car))
		if i < 0 {
			return nil, ErrNotFound
		}
		return slices.Delete(cars, i, i+1), nil
	})
	if err != nil {
		return fmt.Errorf("delete car %q %q: %w", car.Make, car.Model, err)
	}
	return nil
}

// change applies edit to a copy of the cars, saves the result and only then
// makes it visible, so a failure leaves everything as it was.
func (s *Service) change(ctx context.Context, edit func([]Car) ([]Car, error)) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	cars, err := edit(slices.Clone(*s.cars.Load()))
	if err != nil {
		return err
	}
	slices.SortFunc(cars, compareCars)
	if err := s.storage.save(cars, s.credit); err != nil {
		// %v keeps the storage's own error types away from callers.
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	s.cars.Store(&cars)
	return nil
}

// cleanCar returns the car without whitespace around its names, or
// ErrInvalidName.
func cleanCar(car Car) (Car, error) {
	car = trimCar(car)
	for _, name := range []struct{ kind, value string }{{"make", car.Make}, {"model", car.Model}} {
		if name.value == "" {
			return Car{}, fmt.Errorf("%w: the %s is empty", ErrInvalidName, name.kind)
		}
		if !utf8.ValidString(name.value) {
			return Car{}, fmt.Errorf("%w: the %s is not valid UTF-8", ErrInvalidName, name.kind)
		}
	}
	return car, nil
}

func trimCar(car Car) Car {
	return Car{Make: strings.TrimSpace(car.Make), Model: strings.TrimSpace(car.Model)}
}

// foldCase makes names that differ only in case equal. Upper-casing first
// also unites letters with two lower-case forms, such as the Greek σ and ς.
func foldCase(s string) string {
	return strings.ToLower(strings.ToUpper(s))
}

// compareCars orders cars as Get promises. Comparing UTF-8 strings by byte
// gives code point order.
func compareCars(a, b Car) int {
	return cmp.Or(
		strings.Compare(strings.ToLower(a.Make), strings.ToLower(b.Make)),
		strings.Compare(strings.ToLower(a.Model), strings.ToLower(b.Model)),
		strings.Compare(a.Make, b.Make),
		strings.Compare(a.Model, b.Model),
	)
}
