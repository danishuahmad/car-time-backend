// Package cars searches for cars by make and model.
package cars

import "context"

// Car is one distinct make and model.
type Car struct {
	Make  string `json:"make"`
	Model string `json:"model"`
}

// Query holds validated search values. An empty value was not given, and at
// least one is set.
type Query struct {
	// Make matches the whole make, ignoring case.
	Make string
	// Model matches the start of the model name, ignoring case.
	Model string
}

// Result is what a source returns for a search.
type Result struct {
	Cars []Car `json:"cars"`
	// Credit says where the data comes from and which licence applies.
	Credit string `json:"credit"`
}

// Source finds cars.
//
// Search returns the first 50 distinct cars that match the query, sorted by
// make, then model. Sorting compares lower-cased names by code point and
// breaks ties by the original spelling. The credit is set even if no car
// matches. Search must be safe for concurrent use and must stop when ctx is
// cancelled.
type Source interface {
	Search(ctx context.Context, query Query) (Result, error)
}
