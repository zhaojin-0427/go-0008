package sqlite_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"water-pipeline-isolation-verification/storage/sqlite"
)

func TestFoundationSchemaContainsExclusiveValveIndex(t *testing.T) {
	if err := sqlite.ValidateSchema(); err != nil {
		t.Fatal(err)
	}
	schema := sqlite.Schema()
	if !strings.Contains(schema, "WHERE released_at IS NULL") {
		t.Fatal("active valve partial unique index is missing")
	}
}

func TestReadinessRunsDependencyProbes(t *testing.T) {
	want := errors.New("database unavailable")
	checker := sqlite.NewReadiness(func(context.Context) error { return want })
	if got := checker.Ready(context.Background()); !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
