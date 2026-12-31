package carstore_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/danishuahmad/car-time-backend/internal/carstore"
)

// The tests in this file use only exported functions of an open service, so
// they can be reused with another storage. Only the helpers newStorage,
// emptyStorage and open, in file_test.go, know how the cars are stored.

// startingCars are the cars of the first start, in Get's order.
var startingCars = []carstore.Car{
	{Make: "Audi", Model: "A1"},
	{Make: "Audi", Model: "A3"},
	{Make: "Audi", Model: "A4"},
	{Make: "Audi", Model: "Q3"},
	{Make: "Audi", Model: "Q5"},
	{Make: "BMW", Model: "1er"},
	{Make: "BMW", Model: "2er"},
	{Make: "BMW", Model: "3er"},
	{Make: "BMW", Model: "5er"},
	{Make: "BMW", Model: "i4"},
	{Make: "BMW", Model: "X1"},
	{Make: "BMW", Model: "X3"},
	{Make: "BMW", Model: "X5"},
	{Make: "Examplo", Model: "Prototypo"},
	{Make: "Examplo", Model: "Samplon"},
	{Make: "Examplo", Model: "Samplon Plus"},
	{Make: "Honda", Model: "Civic"},
	{Make: "Honda", Model: "CR-V"},
	{Make: "Honda", Model: "HR-V"},
	{Make: "Honda", Model: "Jazz"},
	{Make: "Honda", Model: "ZR-V"},
	{Make: "Mercedes-Benz", Model: "A-Klasse"},
	{Make: "Mercedes-Benz", Model: "C-Klasse"},
	{Make: "Mercedes-Benz", Model: "E-Klasse"},
	{Make: "Mercedes-Benz", Model: "GLC"},
	{Make: "Mercedes-Benz", Model: "S-Klasse"},
	{Make: "Müstermobil", Model: "Probando"},
	{Make: "Müstermobil", Model: "Samplette"},
	{Make: "Müstermobil", Model: "Ärmelix"},
	{Make: "Nissan", Model: "Juke"},
	{Make: "Nissan", Model: "Leaf"},
	{Make: "Nissan", Model: "Micra"},
	{Make: "Nissan", Model: "Qashqai"},
	{Make: "Nissan", Model: "X-Trail"},
	{Make: "Placeholdra", Model: "Dolorix"},
	{Make: "Placeholdra", Model: "Ipsumo"},
	{Make: "Placeholdra", Model: "Lorema"},
	{Make: "Toyota", Model: "Aygo X"},
	{Make: "Toyota", Model: "C-HR"},
	{Make: "Toyota", Model: "Corolla"},
	{Make: "Toyota", Model: "RAV4"},
	{Make: "Toyota", Model: "Yaris"},
}

var (
	samplon     = carstore.Car{Make: "Examplo", Model: "Samplon"}
	samplonPlus = carstore.Car{Make: "Examplo", Model: "Samplon Plus"}
	umlaut      = carstore.Car{Make: "Müstermobil", Model: "Ärmelix"}
)

func TestFirstStart(t *testing.T) {
	t.Parallel()
	storage := emptyStorage(t)
	wantCars(t, open(t, storage), startingCars...)
	wantCars(t, open(t, storage), startingCars...)
}

func TestGet(t *testing.T) {
	t.Parallel()
	bigSamplon := carstore.Car{Make: "Examplo", Model: "Big Samplon"}
	otherMake := carstore.Car{Make: "Examplo Zwei", Model: "Samplon"}
	sigma := carstore.Car{Make: "Σigmoς", Model: "Modelos"}
	store := open(t, newStorage(t, umlaut, otherMake, samplonPlus, sigma, samplon, bigSamplon))
	tests := []struct {
		name  string
		query carstore.Query
		want  []carstore.Car
	}{
		{"all", carstore.Query{}, []carstore.Car{bigSamplon, samplon, samplonPlus, otherMake, umlaut, sigma}},
		{"only whitespace", carstore.Query{Make: " ", Model: "\t"}, []carstore.Car{bigSamplon, samplon, samplonPlus, otherMake, umlaut, sigma}},
		{"make only", carstore.Query{Make: "Examplo"}, []carstore.Car{bigSamplon, samplon, samplonPlus}},
		{"model only", carstore.Query{Model: "Samplon"}, []carstore.Car{samplon, samplonPlus, otherMake}},
		{"both", carstore.Query{Make: "Examplo", Model: "Samplon"}, []carstore.Car{samplon, samplonPlus}},
		{"upper case", carstore.Query{Make: "MÜSTERMOBIL", Model: "ÄRM"}, []carstore.Car{umlaut}},
		{"lower case", carstore.Query{Make: "müstermobil", Model: "ärm"}, []carstore.Car{umlaut}},
		{"letter with two lower-case forms", carstore.Query{Make: "ςigmoσ"}, []carstore.Car{sigma}},
		{"surrounding whitespace", carstore.Query{Make: " Examplo\n", Model: "\tSamplon Plus "}, []carstore.Car{samplonPlus}},
		{"part of make", carstore.Query{Make: "Exampl"}, nil},
		{"later part of model", carstore.Query{Model: "Plus"}, nil},
		{"model of another make", carstore.Query{Make: "Müstermobil", Model: "Samplon"}, nil},
		{"unknown make", carstore.Query{Make: "Nonexisto"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.Get(context.Background(), tt.query)
			if err != nil {
				t.Fatal(err)
			}
			if got.Cars == nil || !slices.Equal(got.Cars, tt.want) {
				t.Errorf("cars = %#v, want %v, not nil", got.Cars, tt.want)
			}
		})
	}
}

func TestGetSorts(t *testing.T) {
	t.Parallel()
	store := open(t, newStorage(t,
		carstore.Car{Make: "Äbrino", Model: "Samplon"},
		carstore.Car{Make: "examplo", Model: "Samplon"},
		carstore.Car{Make: "Examplo", Model: "Samplz"},
		carstore.Car{Make: "Zebrino", Model: "Samplon"},
		carstore.Car{Make: "Examplo", Model: "samplon"},
		carstore.Car{Make: "Examplo", Model: "Samplon"},
		carstore.Car{Make: "examplo", Model: "Sampla"},
	))
	// Case is ignored first, so "examplo Sampla" precedes "Examplo Samplz".
	// Names that differ only in case all stay, ordered by original spelling.
	want := []carstore.Car{
		{Make: "examplo", Model: "Sampla"},
		{Make: "Examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "samplon"},
		{Make: "examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "Samplz"},
		{Make: "Zebrino", Model: "Samplon"},
		{Make: "Äbrino", Model: "Samplon"},
	}
	wantCars(t, store, want...)

	// A change must keep the order too.
	added := carstore.Car{Make: "EXAMPLO", Model: "samplon"}
	if err := store.Add(context.Background(), added); err != nil {
		t.Fatal(err)
	}
	wantCars(t, store, slices.Insert(want, 1, added)...)
}

func TestGetReturnsMoreThan50(t *testing.T) {
	t.Parallel()
	var list, want []carstore.Car
	for i := range 60 {
		list = append(list, carstore.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", 59-i)})
		want = append(want, carstore.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", i)})
	}
	wantCars(t, open(t, newStorage(t, list...)), want...)
}

func TestGetResultBelongsToCaller(t *testing.T) {
	t.Parallel()
	store := open(t, newStorage(t, samplon, samplonPlus))
	got, err := store.Get(context.Background(), carstore.Query{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range got.Cars {
		got.Cars[i] = umlaut
	}
	wantCars(t, store, samplon, samplonPlus)
}

// change is a call of Add, Update or Delete.
type change func(context.Context, *carstore.Service) error

func add(car carstore.Car) change {
	return func(ctx context.Context, s *carstore.Service) error { return s.Add(ctx, car) }
}

func update(current, updated carstore.Car) change {
	return func(ctx context.Context, s *carstore.Service) error { return s.Update(ctx, current, updated) }
}

func remove(car carstore.Car) change {
	return func(ctx context.Context, s *carstore.Service) error { return s.Delete(ctx, car) }
}

// Every test starts with samplon, samplonPlus and umlaut.
func TestChanges(t *testing.T) {
	t.Parallel()
	lower := carstore.Car{Make: "Examplo", Model: "samplon"}
	novum := carstore.Car{Make: "Novumo", Model: "Zweito  Drei"}
	spaced := func(car carstore.Car) carstore.Car {
		return carstore.Car{Make: " \t" + car.Make + "\n", Model: "\u00a0" + car.Model + "  "}
	}
	tests := []struct {
		name   string
		change change
		want   []carstore.Car
	}{
		{"add", add(novum), []carstore.Car{samplon, samplonPlus, umlaut, novum}},
		{"add with whitespace", add(spaced(novum)), []carstore.Car{samplon, samplonPlus, umlaut, novum}},
		{"add in other case", add(lower), []carstore.Car{samplon, lower, samplonPlus, umlaut}},
		{"update", update(samplon, novum), []carstore.Car{samplonPlus, umlaut, novum}},
		{"update with whitespace", update(spaced(samplon), spaced(novum)), []carstore.Car{samplonPlus, umlaut, novum}},
		{"update to other case", update(samplon, lower), []carstore.Car{lower, samplonPlus, umlaut}},
		{"update to own values", update(samplon, samplon), []carstore.Car{samplon, samplonPlus, umlaut}},
		{"update to own values with whitespace", update(samplon, spaced(samplon)), []carstore.Car{samplon, samplonPlus, umlaut}},
		{"delete", remove(samplon), []carstore.Car{samplonPlus, umlaut}},
		{"delete with whitespace", remove(spaced(umlaut)), []carstore.Car{samplon, samplonPlus}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			storage := newStorage(t, samplon, samplonPlus, umlaut)
			store := open(t, storage)
			if err := tt.change(context.Background(), store); err != nil {
				t.Fatal(err)
			}
			wantCars(t, store, tt.want...)
			wantCars(t, open(t, storage), tt.want...)
		})
	}
}

func TestRefusedChanges(t *testing.T) {
	t.Parallel()
	missing := carstore.Car{Make: "Examplo", Model: "Nonexisto"}
	otherCaseModel := carstore.Car{Make: "Examplo", Model: "samplon"}
	otherCaseMake := carstore.Car{Make: "EXAMPLO", Model: "Samplon"}
	spaced := carstore.Car{Make: " Examplo ", Model: "\tSamplon Plus\n"}
	type test struct {
		name   string
		change change
		want   error
	}
	tests := []test{
		{"update missing car", update(missing, umlaut), carstore.ErrNotFound},
		{"update model in other case", update(otherCaseModel, missing), carstore.ErrNotFound},
		{"update make in other case", update(otherCaseMake, missing), carstore.ErrNotFound},
		{"delete missing car", remove(missing), carstore.ErrNotFound},
		{"delete model in other case", remove(otherCaseModel), carstore.ErrNotFound},
		{"delete make in other case", remove(otherCaseMake), carstore.ErrNotFound},
		{"delete empty names", remove(carstore.Car{}), carstore.ErrNotFound},
		{"add existing car", add(samplon), carstore.ErrAlreadyExists},
		{"add existing car with whitespace", add(spaced), carstore.ErrAlreadyExists},
		{"update to another car", update(samplon, umlaut), carstore.ErrAlreadyExists},
		{"update to another car with whitespace", update(samplon, spaced), carstore.ErrAlreadyExists},
	}
	for kind, name := range map[string]string{"empty": "", "only whitespace": " \t\n\u00a0", "invalid UTF-8": "Exampl\xff"} {
		badMake := carstore.Car{Make: name, Model: "Novum"}
		badModel := carstore.Car{Make: "Novumo", Model: name}
		tests = append(tests,
			test{"add make " + kind, add(badMake), carstore.ErrInvalidName},
			test{"add model " + kind, add(badModel), carstore.ErrInvalidName},
			test{"update to make " + kind, update(samplon, badMake), carstore.ErrInvalidName},
			test{"update to model " + kind, update(samplon, badModel), carstore.ErrInvalidName},
		)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			storage := newStorage(t, samplon, samplonPlus, umlaut)
			store := open(t, storage)
			wantError(t, tt.change(context.Background(), store), tt.want)
			wantCars(t, store, samplon, samplonPlus, umlaut)
			wantCars(t, open(t, storage), samplon, samplonPlus, umlaut)
		})
	}
}

func TestCancelledContext(t *testing.T) {
	t.Parallel()
	storage := newStorage(t, samplon, samplonPlus)
	store := open(t, storage)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, call := range map[string]change{
		"get": func(ctx context.Context, s *carstore.Service) error {
			_, err := s.Get(ctx, carstore.Query{})
			return err
		},
		"add":    add(umlaut),
		"update": update(samplon, umlaut),
		"delete": remove(samplon),
	} {
		if err := call(ctx, store); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: error = %v, want context.Canceled", name, err)
		}
	}
	wantCars(t, store, samplon, samplonPlus)
	wantCars(t, open(t, storage), samplon, samplonPlus)
}

func TestRestartKeepsChanges(t *testing.T) {
	t.Parallel()
	storage := emptyStorage(t)
	store := open(t, storage)
	for _, change := range []change{
		add(carstore.Car{Make: "Novumo", Model: "Zweito"}),
		update(umlaut, carstore.Car{Make: "Müstermobil", Model: "Ölix"}),
		remove(samplon),
	} {
		if err := change(context.Background(), store); err != nil {
			t.Fatal(err)
		}
	}
	want := []carstore.Car{
		{Make: "Audi", Model: "A1"},
		{Make: "Audi", Model: "A3"},
		{Make: "Audi", Model: "A4"},
		{Make: "Audi", Model: "Q3"},
		{Make: "Audi", Model: "Q5"},
		{Make: "BMW", Model: "1er"},
		{Make: "BMW", Model: "2er"},
		{Make: "BMW", Model: "3er"},
		{Make: "BMW", Model: "5er"},
		{Make: "BMW", Model: "i4"},
		{Make: "BMW", Model: "X1"},
		{Make: "BMW", Model: "X3"},
		{Make: "BMW", Model: "X5"},
		{Make: "Examplo", Model: "Prototypo"},
		{Make: "Examplo", Model: "Samplon Plus"},
		{Make: "Honda", Model: "Civic"},
		{Make: "Honda", Model: "CR-V"},
		{Make: "Honda", Model: "HR-V"},
		{Make: "Honda", Model: "Jazz"},
		{Make: "Honda", Model: "ZR-V"},
		{Make: "Mercedes-Benz", Model: "A-Klasse"},
		{Make: "Mercedes-Benz", Model: "C-Klasse"},
		{Make: "Mercedes-Benz", Model: "E-Klasse"},
		{Make: "Mercedes-Benz", Model: "GLC"},
		{Make: "Mercedes-Benz", Model: "S-Klasse"},
		{Make: "Müstermobil", Model: "Probando"},
		{Make: "Müstermobil", Model: "Samplette"},
		{Make: "Müstermobil", Model: "Ölix"},
		{Make: "Nissan", Model: "Juke"},
		{Make: "Nissan", Model: "Leaf"},
		{Make: "Nissan", Model: "Micra"},
		{Make: "Nissan", Model: "Qashqai"},
		{Make: "Nissan", Model: "X-Trail"},
		{Make: "Novumo", Model: "Zweito"},
		{Make: "Placeholdra", Model: "Dolorix"},
		{Make: "Placeholdra", Model: "Ipsumo"},
		{Make: "Placeholdra", Model: "Lorema"},
		{Make: "Toyota", Model: "Aygo X"},
		{Make: "Toyota", Model: "C-HR"},
		{Make: "Toyota", Model: "Corolla"},
		{Make: "Toyota", Model: "RAV4"},
		{Make: "Toyota", Model: "Yaris"},
	}
	wantCars(t, store, want...)
	wantCars(t, open(t, storage), want...)
}

func TestRestartWithoutCars(t *testing.T) {
	t.Parallel()
	storage := emptyStorage(t)
	store := open(t, storage)
	for _, car := range startingCars {
		if err := store.Delete(context.Background(), car); err != nil {
			t.Fatal(err)
		}
	}
	wantCars(t, store)
	reopened := open(t, storage)
	wantCars(t, reopened)
	if err := reopened.Add(context.Background(), samplon); err != nil {
		t.Fatal(err)
	}
	wantCars(t, open(t, storage), samplon)
}

// Each worker changes a car of its own, and all of them race for the same
// three changes, of which exactly one each may succeed.
func TestConcurrentUse(t *testing.T) {
	t.Parallel()
	kept := carstore.Car{Make: "Examplo", Model: "Kept"}
	shared := carstore.Car{Make: "Examplo", Model: "Shared"}
	doomed := carstore.Car{Make: "Examplo", Model: "Doomed"}
	contended := carstore.Car{Make: "Examplo", Model: "Contended"}
	storage := newStorage(t, kept, shared, doomed)
	store := open(t, storage)
	ctx := context.Background()

	has := func(car carstore.Car) bool {
		got, err := store.Get(ctx, carstore.Query{})
		if err != nil {
			t.Errorf("Get() error = %v", err)
		}
		return slices.Contains(got.Cars, car)
	}
	must := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	var added, updated, deleted, winner atomic.Int32
	race := func(err, lost error, won *atomic.Int32) bool {
		if err != nil && !errors.Is(err, lost) {
			t.Errorf("error = %v, want nil or %v", err, lost)
		}
		if err == nil {
			won.Add(1)
		}
		return err == nil
	}

	const workers = 8
	start, finished := make(chan struct{}), make(chan struct{})
	var writers, readers sync.WaitGroup
	for i := range workers {
		writers.Go(func() {
			<-start
			own := carstore.Car{Make: "Examplo", Model: fmt.Sprintf("Own %d", i)}
			changed := carstore.Car{Make: "Examplo", Model: fmt.Sprintf("Changed %d", i)}
			must(store.Add(ctx, own))
			if !has(own) {
				t.Errorf("%v is missing after its add", own)
			}
			race(store.Add(ctx, contended), carstore.ErrAlreadyExists, &added)
			must(store.Update(ctx, own, changed))
			if has(own) || !has(changed) {
				t.Errorf("%v is not changed after its update", own)
			}
			sharedBy := carstore.Car{Make: "Examplo", Model: fmt.Sprintf("Shared by %d", i)}
			if race(store.Update(ctx, shared, sharedBy), carstore.ErrNotFound, &updated) {
				winner.Store(int32(i))
			}
			race(store.Delete(ctx, doomed), carstore.ErrNotFound, &deleted)
			if i%2 == 0 {
				must(store.Delete(ctx, changed))
				if has(changed) {
					t.Errorf("%v is still there after its delete", changed)
				}
			}
		})
	}
	for range 2 {
		readers.Go(func() {
			<-start
			for {
				if !has(kept) {
					t.Errorf("%v is missing during other changes", kept)
				}
				select {
				case <-finished:
					return
				default:
				}
			}
		})
	}
	close(start)
	writers.Wait()
	close(finished)
	readers.Wait()

	if added.Load() != 1 || updated.Load() != 1 || deleted.Load() != 1 {
		t.Errorf("shared changes succeeded %d, %d and %d times, want once each", added.Load(), updated.Load(), deleted.Load())
	}
	want := []carstore.Car{
		{Make: "Examplo", Model: "Changed 1"},
		{Make: "Examplo", Model: "Changed 3"},
		{Make: "Examplo", Model: "Changed 5"},
		{Make: "Examplo", Model: "Changed 7"},
		contended,
		kept,
		{Make: "Examplo", Model: fmt.Sprintf("Shared by %d", winner.Load())},
	}
	wantCars(t, store, want...)
	wantCars(t, open(t, storage), want...)
}

// wantCars checks that the service holds exactly these cars, in this order.
func wantCars(t *testing.T, store *carstore.Service, want ...carstore.Car) {
	t.Helper()
	got, err := store.Get(context.Background(), carstore.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Cars == nil || !slices.Equal(got.Cars, want) {
		t.Errorf("cars = %#v\nwant   %v, not nil", got.Cars, want)
	}
}

// wantError checks that err is want and none of the service's other errors.
func wantError(t *testing.T, err, want error) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want %v", want)
	}
	for _, target := range []error{carstore.ErrNotFound, carstore.ErrAlreadyExists, carstore.ErrInvalidName, carstore.ErrStorage} {
		if got := errors.Is(err, target); got != (target == want) {
			t.Errorf("errors.Is(%q, %q) = %t", err, target, got)
		}
	}
}
