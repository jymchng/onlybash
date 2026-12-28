package config

import (
	"reflect"
	"slices"
	"sync"
)

// A turn reads the settings files dozens of times, so that a change counts at
// once. The files are read each time; what the same bytes mean is worked out
// once.
var decoded struct {
	sync.RWMutex
	files map[string]*Settings // by content; nobody changes these
}

const (
	maxDecoded     = 32       // contents remembered; a daemon has as many as its folders have files
	maxDecodedSize = 64 << 10 // of one content; larger ones are decoded each time
)

// decodeKnown fills s, which must be new, from the content of a settings file.
// Unknown keys are listed in s.unknown. s is the caller's own, to change as it
// likes.
func decodeKnown(data []byte, s *Settings) error {
	decoded.RLock()
	known := decoded.files[string(data)]
	decoded.RUnlock()
	if known == nil {
		var now Settings
		if err := decodeAnew(data, &now); err != nil || len(data) > maxDecodedSize {
			*s = now
			return err
		}
		known = &now
		decoded.Lock()
		if decoded.files == nil || len(decoded.files) >= maxDecoded {
			decoded.files = map[string]*Settings{}
		}
		decoded.files[string(data)] = known
		decoded.Unlock()
	}
	*s = *known
	cloneInto(reflect.ValueOf(s).Elem())
	s.unknown, s.limits = slices.Clone(s.unknown), slices.Clone(s.limits)
	return nil
}

// cloneInto replaces everything that v, a copy, still shares with its
// original. Unexported fields stay as they are: decodeKnown copies those of
// Settings, and the types in it have none that point anywhere (a test looks).
func cloneInto(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				cloneInto(f)
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			c := reflect.New(v.Type().Elem())
			c.Elem().Set(v.Elem())
			cloneInto(c.Elem())
			v.Set(c)
		}
	case reflect.Interface:
		if !v.IsNil() {
			c := reflect.New(v.Elem().Type()).Elem()
			c.Set(v.Elem())
			cloneInto(c)
			v.Set(c)
		}
	case reflect.Slice:
		if !v.IsNil() {
			c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(c, v)
			if !sharesNothing(v.Type().Elem()) {
				for i := range c.Len() {
					cloneInto(c.Index(i))
				}
			}
			v.Set(c)
		}
	case reflect.Array:
		for i := range v.Len() {
			cloneInto(v.Index(i))
		}
	case reflect.Map:
		if !v.IsNil() {
			c := reflect.MakeMapWithSize(v.Type(), v.Len())
			for it := v.MapRange(); it.Next(); {
				e := reflect.New(v.Type().Elem()).Elem()
				e.Set(it.Value())
				cloneInto(e)
				c.SetMapIndex(it.Key(), e)
			}
			v.Set(c)
		}
	}
}

// sharesNothing says that values of type t share nothing when they are copied.
func sharesNothing(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct, reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Array, reflect.Map:
		return false
	}
	return true
}
