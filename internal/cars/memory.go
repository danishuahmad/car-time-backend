package cars

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

const maxResults = 50

const sampleCredit = "Made-up sample data, not real cars. No third-party licence applies."

// MemorySource searches a fixed list of made-up cars.
type MemorySource struct {
	cars []Car // sorted, without duplicates, never changed
}

// NewMemorySource returns a source for a copy of the given cars. They must be
// made up, because the source's credit says so.
func NewMemorySource(cars []Car) *MemorySource {
	sorted := slices.Clone(cars)
	slices.SortFunc(sorted, compareCars)
	return &MemorySource{cars: slices.Compact(sorted)}
}

// SampleCars returns the made-up cars that the running server uses.
func SampleCars() []Car {
	return []Car{
		{Make: "Examplo", Model: "Prototypo"},
		{Make: "Examplo", Model: "Samplon"},
		{Make: "Examplo", Model: "Samplon Plus"},
		{Make: "Müstermobil", Model: "Ärmelix"},
		{Make: "Müstermobil", Model: "Probando"},
		{Make: "Müstermobil", Model: "Samplette"},
		{Make: "Placeholdra", Model: "Dolorix"},
		{Make: "Placeholdra", Model: "Ipsumo"},
		{Make: "Placeholdra", Model: "Lorema"},
	}
}

// Search implements Source.
func (s *MemorySource) Search(ctx context.Context, query Query) (Result, error) {
	wantMake, wantModel := foldCase(query.Make), foldCase(query.Model)
	result := Result{Cars: []Car{}, Credit: sampleCredit}
	for _, car := range s.cars {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("search cars in memory: %w", err)
		}
		if wantMake != "" && foldCase(car.Make) != wantMake {
			continue
		}
		if !strings.HasPrefix(foldCase(car.Model), wantModel) {
			continue
		}
		result.Cars = append(result.Cars, car)
		if len(result.Cars) == maxResults {
			break
		}
	}
	return result, nil
}

// foldCase makes names that differ only in case equal. Upper-casing first
// also unites letters with two lower-case forms, such as the Greek σ and ς.
func foldCase(s string) string {
	return strings.ToLower(strings.ToUpper(s))
}

// compareCars orders cars as Source requires. Comparing UTF-8 strings by byte
// gives code point order.
func compareCars(a, b Car) int {
	return cmp.Or(
		strings.Compare(strings.ToLower(a.Make), strings.ToLower(b.Make)),
		strings.Compare(strings.ToLower(a.Model), strings.ToLower(b.Model)),
		strings.Compare(a.Make, b.Make),
		strings.Compare(a.Model, b.Model),
	)
}
