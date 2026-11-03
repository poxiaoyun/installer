package utils

import "k8s.io/apimachinery/pkg/api/equality"

func EqualMapValues(a, b map[string]any) bool {
	return equality.Semantic.DeepEqual(a, b)
}

// GetValue reads a nested value from a values map by path. It reports whether
// the path resolved to a non-nil value; an empty path resolves to nothing.
func GetValue(values map[string]any, path ...string) (any, bool) {
	if len(path) == 0 {
		return nil, false
	}
	var current any = values
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	if current == nil {
		return nil, false
	}
	return current, true
}

// GetGlobalPaused reads the values.global.paused execution control from a
// values map. The control accepts the bool true and the string "true"; any
// other value, shape, or absence means the instance is not paused. Pause is an
// independent control from global.replicas.
func GetGlobalPaused(values map[string]any) bool {
	paused, ok := GetValue(values, "global", "paused")
	if !ok {
		return false
	}
	return paused == true || paused == "true"
}
