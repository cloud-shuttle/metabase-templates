package config

import "testing"

func TestNamedTargetIgnoresConflictingDatabase(t *testing.T) {
	file := File{Targets: map[string]Target{
		"production": {Database: "Warehouse", Schema: "analytics", Collection: "Published"},
	}}
	got, err := Resolve(file, "production", "", "Staging", "", "Drafts")
	if err != nil {
		t.Fatal(err)
	}
	if got.Database != "Warehouse" || got.Collection != "Published" {
		t.Fatalf("mixed pair was not rejected: %+v", got)
	}
	if got.Schema != "analytics" {
		t.Fatalf("schema = %s", got.Schema)
	}
}

func TestUnknownTarget(t *testing.T) {
	_, err := Resolve(File{}, "lab", "", "", "", "")
	if err == nil {
		t.Fatal("expected unknown target")
	}
}

func TestUnsetTargetLeavesDatabaseEmpty(t *testing.T) {
	got, err := Resolve(File{}, "", "http://localhost:3000", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "http://localhost:3000" {
		t.Fatalf("url = %s", got.URL)
	}
	if got.Database != "" || got.Collection != "" {
		t.Fatalf("database or collection was filled in: %+v", got)
	}
	if err := got.RequireDatabase(); err == nil {
		t.Fatal("expected a missing database error")
	}
}

func TestLocalConfigTarget(t *testing.T) {
	file := File{URL: "http://metabase.internal:3000", Targets: map[string]Target{
		"local": {Database: "Sample Database", Collection: "Templates"},
	}}
	got, err := Resolve(file, "local", "", "other", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "http://metabase.internal:3000" || got.Database != "Sample Database" || got.Collection != "Templates" {
		t.Fatalf("%+v", got)
	}
}
