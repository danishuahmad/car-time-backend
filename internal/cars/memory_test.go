package cars_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/danishuahmad/car-time-backend/internal/cars"
)

const sampleCredit = "Made-up sample data, not real cars. No third-party licence applies."

func TestMemorySourceSortsAndRemovesDuplicates(t *testing.T) {
	source := cars.NewMemorySource([]cars.Car{
		{Make: "Äbrino", Model: "Samplon"},
		{Make: "examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "Samplz"},
		{Make: "Zebrino", Model: "Samplon"},
		{Make: "Examplo", Model: "samplon"},
		{Make: "Examplo", Model: "Samplon"},
		{Make: "Äbrino", Model: "Samplon"},
		{Make: "examplo", Model: "Sampla"},
		{Make: "Examplo", Model: "Samplon"},
	})
	// Case is ignored first, so "examplo Sampla" precedes "Examplo Samplz".
	// Names that differ only in case all stay, ordered by original spelling.
	want := []cars.Car{
		{Make: "examplo", Model: "Sampla"},
		{Make: "Examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "samplon"},
		{Make: "examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "Samplz"},
		{Make: "Zebrino", Model: "Samplon"},
		{Make: "Äbrino", Model: "Samplon"},
	}
	result, err := source.Search(context.Background(), cars.Query{Model: "sa"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Cars, want) {
		t.Errorf("cars = %v\nwant   %v", result.Cars, want)
	}
}

func TestMemorySourceReturnsFirst50(t *testing.T) {
	var list, want []cars.Car
	for i := 59; i >= 0; i-- { // last first, and each car twice
		car := cars.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", i)}
		list = append(list, car, car)
	}
	for i := range 50 {
		want = append(want, cars.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", i)})
	}
	result, err := cars.NewMemorySource(list).Search(context.Background(), cars.Query{Make: "examplo"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Cars, want) {
		t.Errorf("got %d cars: %v\nwant the first 50: %v", len(result.Cars), result.Cars, want)
	}
}

func TestMemorySourceStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := cars.NewMemorySource(cars.SampleCars()).Search(ctx, cars.Query{Make: "examplo"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Search() error = %v, want context.Canceled", err)
	}
}

func TestSampleCars(t *testing.T) {
	distinct, makes := map[cars.Car]bool{}, map[string]bool{}
	for _, car := range cars.SampleCars() {
		distinct[car], makes[car.Make] = true, true
	}
	if len(distinct) < 8 || len(makes) < 3 {
		t.Errorf("got %d cars from %d makes, want at least 8 from at least 3", len(distinct), len(makes))
	}
}
