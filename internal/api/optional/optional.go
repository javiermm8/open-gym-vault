// Package optional tells apart the fields a client didn't send from the ones it set to null.
package optional

import "encoding/json"

// Field is the zero value if it wasn't in the JSON. If it was null, Set is true and Value is nil.
type Field[T any] struct {
	Set   bool
	Value *T
}

func (f *Field[T]) UnmarshalJSON(b []byte) error {
	f.Set = true
	f.Value = nil // json leaves it like this for null
	return json.Unmarshal(b, &f.Value)
}

func (f Field[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(f.Value)
}
