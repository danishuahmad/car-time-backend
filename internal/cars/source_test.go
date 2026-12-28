package cars_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danishuahmad/car-time-backend/internal/cars"
	"github.com/danishuahmad/car-time-backend/internal/carstore"
)

const sampleCredit = "Made-up sample data, not real cars. No third-party licence applies."

// newStore returns a store with exactly these cars and sampleCredit.
func newStore(t *testing.T, list ...cars.Car) *carstore.Service {
	t.Helper()
	// The cars file has the same layout as a search result.
	data, err := json.Marshal(cars.Result{Cars: list, Credit: sampleCredit})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cars.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := carstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestSourceReturnsFirst50(t *testing.T) {
	var list, want []cars.Car
	for i := 59; i >= 0; i-- { // last first
		list = append(list, cars.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", i)})
	}
	for i := range 50 {
		want = append(want, cars.Car{Make: "Examplo", Model: fmt.Sprintf("Samplon %02d", i)})
	}
	result, err := cars.NewSource(newStore(t, list...)).Search(context.Background(), cars.Query{Make: "examplo"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Cars, want) {
		t.Errorf("got %d cars: %v\nwant the first 50: %v", len(result.Cars), result.Cars, want)
	}
	if result.Credit != sampleCredit {
		t.Errorf("credit = %q, want %q", result.Credit, sampleCredit)
	}
}

func TestSourceStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := cars.NewSource(newStore(t, cars.Car{Make: "Examplo", Model: "Samplon"}))
	if _, err := source.Search(ctx, cars.Query{Make: "examplo"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Search() error = %v, want context.Canceled", err)
	}
}

func TestSearchShowsStoreChanges(t *testing.T) {
	store := newStore(t, cars.Car{Make: "Examplo", Model: "Samplon"})
	source := cars.NewSource(store)
	check := func(list string) {
		t.Helper()
		rec := search(slog.DiscardHandler, source, waitLimit, "make=novumo")
		checkResponse(t, rec, http.StatusOK)
		want := `{"cars":` + list + `,"credit":"` + sampleCredit + `"}`
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Errorf("body = %s, want %s", got, want)
		}
	}
	car := carstore.Car{Make: "Novumo", Model: "Zweito"}
	check("[]")
	if err := store.Add(context.Background(), car); err != nil {
		t.Fatal(err)
	}
	check(`[{"make":"Novumo","model":"Zweito"}]`)
	if err := store.Delete(context.Background(), car); err != nil {
		t.Fatal(err)
	}
	check("[]")
}

// A time limit of 0 has passed before the store is asked.
func TestSearchStoreTooSlow(t *testing.T) {
	source := cars.NewSource(newStore(t, cars.Car{Make: "Examplo", Model: "Samplon"}))
	rec := search(slog.DiscardHandler, source, 0, "make=examplo")
	checkError(t, rec, http.StatusGatewayTimeout, "source_timeout")
}
