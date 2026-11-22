package db

import (
	"reflect"
	"strconv"
)

// fallbackFor reads one field's hardcoded fallback value off its `fallback`
// struct tag via reflection - e.g.
// fallbackFor[int](reflect.TypeOf(types.EffectiveGeneralSettings{}), "MonitorIntervalSeconds").
// Shared by every Effective* settings resolver (general/network/system/
// wireless) so each new settings kind doesn't reinvent this - see
// types.EffectiveGeneralSettings' doc comment for why `fallback`, not
// `default`. Panics on an unknown field, an unparsable tag, or an
// unsupported field type - all are programmer errors (a typo'd field name,
// a bad literal, a field type this was never extended for), never a
// runtime/user condition, so failing loudly beats silently returning a
// zero value.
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
