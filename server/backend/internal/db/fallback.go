package db

import (
	"reflect"
	"strconv"
)

// fallbackFor reads a field's hardcoded fallback value off its `fallback`
// struct tag via reflection - shared by every Effective* settings resolver.
// See types.EffectiveGeneralSettings' doc comment for why `fallback`, not
// `default`. Panics on an unknown field, unparsable tag, or unsupported
// field type - all programmer errors, so failing loudly beats a silent zero
// value.
func fallbackFor[T any](t reflect.Type, fieldName string) T {
	field, ok := t.FieldByName(fieldName)
	if !ok {
		panic("settings: unknown field " + fieldName + " on " + t.Name())
	}
	tag := field.Tag.Get("fallback")

	var zero T
	switch any(zero).(type) {
	case int:
		v, err := strconv.Atoi(tag)
		if err != nil {
			panic("settings: field " + fieldName + " has an invalid int fallback tag: " + err.Error())
		}
		return any(v).(T)
	case bool:
		v, err := strconv.ParseBool(tag)
		if err != nil {
			panic("settings: field " + fieldName + " has an invalid bool fallback tag: " + err.Error())
		}
		return any(v).(T)
	case string:
		return any(tag).(T)
	default:
		panic("settings: field " + fieldName + " has an unsupported fallback type")
	}
}
