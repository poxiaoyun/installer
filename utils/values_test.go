package utils

import "testing"

func TestGetValue(t *testing.T) {
	values := map[string]any{
		"global": map[string]any{"paused": true, "nested": map[string]any{"key": "v"}},
		"nil":    nil,
	}
	if v, ok := GetValue(values, "global", "paused"); !ok || v != true {
		t.Errorf("GetValue(global.paused) = %v, %v; want true, true", v, ok)
	}
	if v, ok := GetValue(values, "global", "nested", "key"); !ok || v != "v" {
		t.Errorf("GetValue(global.nested.key) = %v, %v; want v, true", v, ok)
	}
	if _, ok := GetValue(values, "global", "missing"); ok {
		t.Error("GetValue(global.missing) resolved, want miss")
	}
	if _, ok := GetValue(values, "global", "paused", "deeper"); ok {
		t.Error("GetValue through non-map resolved, want miss")
	}
	if _, ok := GetValue(values, "nil"); ok {
		t.Error("GetValue(nil key) resolved, want miss")
	}
	if _, ok := GetValue(values); ok {
		t.Error("GetValue with empty path resolved, want miss")
	}
}

func TestGetGlobalPaused(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]any
		want   bool
	}{
		{"bool true", map[string]any{"global": map[string]any{"paused": true}}, true},
		{"string true", map[string]any{"global": map[string]any{"paused": "true"}}, true},
		{"bool false", map[string]any{"global": map[string]any{"paused": false}}, false},
		{"missing paused", map[string]any{"global": map[string]any{}}, false},
		{"missing global", map[string]any{}, false},
		{"nil values", nil, false},
	}
	for _, tc := range cases {
		if got := GetGlobalPaused(tc.values); got != tc.want {
			t.Errorf("%s: GetGlobalPaused() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
