package variables

import (
	"strconv"
)

type Provider interface {
	Get(string) string
	ExpandValue(string) string
	//Env() map[string]string
}

// Default returns a job variable value by key if it is defined or
// the caller supplied default value if not.
func Default(v Provider, key, defaultValue string) string {
	if v.Get(key) == "" {
		return defaultValue
	}

	return v.Get(key)
}

// DefaultBool returns a bool value parsed from a variable by it's
// key. If the key doesn't exist, the default value provided is returned.
func DefaultBool(v Provider, key string, defaultValue bool) bool {
	if v.Get(key) == "" {
		return defaultValue
	}

	val, err := strconv.ParseBool(v.Get(key))
	if err != nil {
		return defaultValue
	}
	return val
}

// DefaultIntClamp clamps and returns an int value parsed from a
// variable by it's key. If the key doesn't exist, the default value is clamped
// and returned.
func DefaultIntClamp(v Provider, key string, defaultValue, min, max int) int {
	var val int
	if v.Get(key) == "" {
		val = defaultValue
	} else {
		var err error
		val, err = strconv.Atoi(v.Get(key))
		if err != nil {
			return defaultValue
		}
	}

	if val < min {
		return min
	}
	if val > max {
		return max
	}
	return val
}
