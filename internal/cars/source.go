package cars

import (
	"context"
	"fmt"

	"github.com/danishuahmad/car-time-backend/internal/carstore"
)

const maxResults = 50

// NewSource returns the source that searches the cars in store.
func NewSource(store *carstore.Service) Source {
	return storeSource{store: store}
}

type storeSource struct {
	store *carstore.Service
}

// Search implements Source.
func (s storeSource) Search(ctx context.Context, query Query) (Result, error) {
	found, err := s.store.Get(ctx, carstore.Query(query))
	if err != nil {
		return Result{}, fmt.Errorf("search cars: %w", err)
	}
	first := found.Cars[:min(len(found.Cars), maxResults)]
	result := Result{Cars: make([]Car, 0, len(first)), Credit: found.Credit}
	for _, car := range first {
		result.Cars = append(result.Cars, Car(car))
	}
	return result, nil
}
