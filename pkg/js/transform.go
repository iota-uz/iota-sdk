// Package js provides this package.
package js

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
)

// ToJS transforms a Go struct into a JavaScript object representation.
// It supports basic types, nested structs, maps, slices, and can include
// function references.
func ToJS(v interface{}) (string, error) {
	return (encoder{}).encode(reflect.ValueOf(v))
}

// MustToJS is like ToJS but panics if an error occurs.
// This is useful in contexts where errors are unexpected and indicate
// a programming error rather than runtime conditions.
//
// Example:
//
//	data := []string{"a", "b", "c"}
//	jsCode := js.MustToJS(data)
//	// jsCode is "['a','b','c']"
func MustToJS(v interface{}) string {
	result, err := ToJS(v)
	if err != nil {
		panic(fmt.Sprintf("js.MustToJS: failed to convert to JavaScript: %v", err))
	}
	return result
}

// ToJSON encodes the same option structure as ToJS, using encodeExpression
// to replace typed JavaScript expressions with JSON values.
func ToJSON(v any, encodeExpression func(string) (json.RawMessage, error)) (string, error) {
	return (encoder{expression: encodeExpression}).encode(reflect.ValueOf(v))
}

type encoder struct {
	expression func(string) (json.RawMessage, error)
}

func (e encoder) quote(s string) string {
	if e.expression != nil {
		encoded, _ := json.Marshal(s) //nolint:errchkjson // A string always encodes as JSON.
		return string(encoded)
	}

	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "'", "\\'")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\t", "\\t")
	return fmt.Sprintf("'%s'", s)
}

func (e encoder) encode(v reflect.Value) (string, error) {
	// Handle nil values
	if !v.IsValid() || (v.Kind() == reflect.Ptr && v.IsNil()) {
		return "null", nil
	}

	// Dereference pointers
	if v.Kind() == reflect.Ptr {
		return e.encode(v.Elem())
	}

	// Check if the value is a templ.JSExpression
	if v.Type().String() == "templ.JSExpression" {
		if e.expression != nil {
			encoded, err := e.expression(v.String())
			return string(encoded), err
		}
		return v.String(), nil
	}

	switch v.Kind() {
	case reflect.Invalid:
		return "null", nil

	case reflect.Bool:
		return fmt.Sprintf("%v", v.Bool()), nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%v", v.Int()), nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fmt.Sprintf("%v", v.Uint()), nil

	case reflect.Float32, reflect.Float64:
		value := v.Float()
		if e.expression != nil && (math.IsNaN(value) || math.IsInf(value, 0)) {
			return "null", nil
		}
		return fmt.Sprintf("%v", value), nil

	case reflect.Complex64, reflect.Complex128:
		return e.quote(fmt.Sprint(v.Complex())), nil

	case reflect.String:
		return e.quote(v.String()), nil

	case reflect.Func:
		if e.expression != nil {
			return "", fmt.Errorf("cannot encode Go function %s as JSON", v.Type())
		}
		// For function types, we create a placeholder that can be filled in
		// with a real function reference later
		return fmt.Sprintf("/* function reference: %s */", v.Type()), nil

	case reflect.Interface:
		// Unwrap interface and recursively process the contained value
		return e.encode(v.Elem())

	case reflect.Chan, reflect.Ptr, reflect.UnsafePointer, reflect.Uintptr:
		// For these types, try to marshal to JSON if possible
		js, err := json.Marshal(v.Interface())
		if err != nil {
			return "", err
		}
		return string(js), nil

	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return "[]", nil
		}

		parts := make([]string, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			part, err := e.encode(v.Index(i))
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}

		return fmt.Sprintf("[%s]", strings.Join(parts, ",")), nil

	case reflect.Map:
		if v.Len() == 0 {
			return "{}", nil
		}

		parts := make([]string, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			k := iter.Key()
			val := iter.Value()

			keyStr := k.String()
			if k.Kind() != reflect.String {
				keyBytes, err := json.Marshal(k.Interface())
				if err != nil {
					return "", err
				}
				keyStr = string(keyBytes)
			}

			valueStr, err := e.encode(val)
			if err != nil {
				return "", err
			}

			// Format the key appropriately for JS
			keyJS := keyStr
			if e.expression != nil {
				keyJS = e.quote(keyStr)
			} else if k.Kind() == reflect.String {
				keyJS = fmt.Sprintf("'%s'", strings.ReplaceAll(keyStr, "'", "\\'"))
			}

			parts = append(parts, fmt.Sprintf("%s: %s", keyJS, valueStr))
		}

		return fmt.Sprintf("{%s}", strings.Join(parts, ",")), nil

	case reflect.Struct:
		t := v.Type()
		if v.NumField() == 0 {
			return "{}", nil
		}

		parts := make([]string, 0, v.NumField())
		for i := 0; i < v.NumField(); i++ {
			field := t.Field(i)
			fieldValue := v.Field(i)

			// Skip unexported fields
			if !fieldValue.CanInterface() {
				continue
			}

			// Get the field name, respecting json tags
			fieldName := field.Name
			jsonTag := field.Tag.Get("json")

			// Process json tag if present
			omitEmpty := false
			if jsonTag != "" {
				tagParts := strings.Split(jsonTag, ",")

				// Check if field should be omitted
				if tagParts[0] == "-" {
					// Skip this field if json tag is "-"
					continue
				}

				// Set field name from tag if not "-"
				if tagParts[0] != "" {
					fieldName = tagParts[0]
				}

				// Check for omitempty tag
				for _, opt := range tagParts[1:] {
					if opt == "omitempty" {
						omitEmpty = true
						break
					}
				}
			}

			// Handle omitempty
			if omitEmpty {
				// Check if the field is empty
				isZero := false

				switch fieldValue.Kind() {
				case reflect.Invalid:
					isZero = true
				case reflect.Bool:
					isZero = !fieldValue.Bool()
				case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
					isZero = fieldValue.Int() == 0
				case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
					isZero = fieldValue.Uint() == 0
				case reflect.Float32, reflect.Float64:
					isZero = fieldValue.Float() == 0
				case reflect.Complex64, reflect.Complex128:
					isZero = fieldValue.Complex() == complex(0, 0)
				case reflect.String:
					isZero = fieldValue.String() == ""
				case reflect.Uintptr, reflect.UnsafePointer:
					isZero = fieldValue.Pointer() == 0
				case reflect.Map, reflect.Slice, reflect.Array:
					isZero = fieldValue.Len() == 0
				case reflect.Struct:
					isZero = false // Can't easily determine if struct is zero
				case reflect.Chan, reflect.Func, reflect.Ptr, reflect.Interface:
					isZero = fieldValue.IsNil()
				}

				if isZero {
					continue
				}
			}

			valueStr, err := e.encode(fieldValue)
			if err != nil {
				return "", err
			}

			parts = append(parts, fmt.Sprintf("%s: %s", e.quote(fieldName), valueStr))
		}

		return fmt.Sprintf("{%s}", strings.Join(parts, ",")), nil

	default:
		// For other types, try to marshal to JSON and use that
		js, err := json.Marshal(v.Interface())
		if err != nil {
			return "", fmt.Errorf("unsupported type %s: %w", v.Type(), err)
		}
		return string(js), nil
	}
}
