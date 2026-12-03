package main

import (
	"reflect"
	"testing"
)

var dash = map[string]any{"parameters": []any{
	map[string]any{"id": "b1", "slug": "region", "type": "string/=", "default": []any{"North"}},
	map[string]any{"id": "f1", "slug": "fy", "type": "string/="},
}}

func TestGivenValuesBeatDefaultsAndUnsetFiltersAreLeftOut(t *testing.T) {
	got, err := dashboardParams(dash, map[string]string{"fy": "2026"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["b1"].value, []any{"North"}) || !reflect.DeepEqual(got["f1"].value, []any{"2026"}) {
		t.Fatalf("got %+v", got)
	}
	got, _ = dashboardParams(dash, map[string]string{"region": "South"})
	if !reflect.DeepEqual(got["b1"].value, []any{"South"}) {
		t.Fatalf("a given value should replace the default, got %+v", got["b1"])
	}
	if _, ok := got["f1"]; ok {
		t.Fatal("a filter with no value and no default should not be sent")
	}
}

func TestAnUnknownFilterIsAnError(t *testing.T) {
	if _, err := dashboardParams(dash, map[string]string{"nope": "x"}); err == nil {
		t.Fatal("want an error for a filter the dashboard does not have")
	}
}

func TestOnlyTheFiltersACardIsMappedToAreSent(t *testing.T) {
	values, _ := dashboardParams(dash, map[string]string{"fy": "2026"})
	dc := map[string]any{"parameter_mappings": []any{map[string]any{"parameter_id": "f1", "target": []any{"variable", []any{"template-tag", "fy"}}}}}
	got := cardParams(dc, values)
	if len(got) != 1 || got[0]["id"] != "f1" || !reflect.DeepEqual(got[0]["value"], []any{"2026"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestCellsAreWrittenWithoutExponents(t *testing.T) {
	if cellText(float64(12345678)) != "12345678" || cellText(nil) != "" || cellText("a") != "a" {
		t.Fatal("unexpected cell text")
	}
}
