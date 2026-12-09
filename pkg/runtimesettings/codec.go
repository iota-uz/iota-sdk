package runtimesettings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// NormalizeValue converts and validates a Go value against def.Type and def.Options.
// It does not invoke def.Validate.
func NormalizeValue(def Definition, value any) (any, error) {
	if value == nil {
		return nil, fmt.Errorf("%w: value for %q cannot be nil", ErrTypeMismatch, def.Key)
	}
	switch def.Type {
	case TypeBool:
		v, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects bool, got %T", ErrTypeMismatch, def.Key, value)
		}
		return v, nil

	case TypeInt64:
		switch v := value.(type) {
		case int64:
			return v, nil
		case int:
			return int64(v), nil
		case int32:
			return int64(v), nil
		case int16:
			return int64(v), nil
		case int8:
			return int64(v), nil
		default:
			return nil, fmt.Errorf("%w: setting %q expects int64, got %T", ErrTypeMismatch, def.Key, value)
		}

	case TypeFloat64:
		var f float64
		switch v := value.(type) {
		case float64:
			f = v
		case float32:
			f = float64(v)
		case int64:
			f = float64(v)
		case int:
			f = float64(v)
		default:
			return nil, fmt.Errorf("%w: setting %q expects float64, got %T", ErrTypeMismatch, def.Key, value)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%w: setting %q must be a finite number", ErrValidationFailed, def.Key)
		}
		return f, nil

	case TypeDuration:
		v, ok := value.(time.Duration)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects time.Duration, got %T", ErrTypeMismatch, def.Key, value)
		}
		return v, nil

	case TypeString:
		v, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects string, got %T", ErrTypeMismatch, def.Key, value)
		}
		if containsNUL(v) {
			return nil, fmt.Errorf("%w: setting %q cannot contain NUL characters", ErrValidationFailed, def.Key)
		}
		return v, nil

	case TypeEnum:
		v, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects string enum value, got %T", ErrTypeMismatch, def.Key, value)
		}
		if containsNUL(v) {
			return nil, fmt.Errorf("%w: setting %q cannot contain NUL characters", ErrValidationFailed, def.Key)
		}
		if !def.hasEnumOption(v) {
			return nil, fmt.Errorf("%w: value %q is not an allowed option for %q", ErrValidationFailed, v, def.Key)
		}
		return v, nil

	default:
		return nil, fmt.Errorf("%w: unsupported setting type %q", ErrInvalidDefinition, def.Type)
	}
}

// ParseJSONValue strictly decodes a JSON payload into the canonical Go type for def.
func ParseJSONValue(def Definition, raw []byte) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%w: value is required for %q", ErrTypeMismatch, def.Key)
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON value for %q: %v", ErrTypeMismatch, def.Key, err)
	}
	// Reject trailing tokens.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing JSON data in value for %q", ErrTypeMismatch, def.Key)
	}

	switch def.Type {
	case TypeBool:
		v, ok := decoded.(bool)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects a JSON boolean", ErrTypeMismatch, def.Key)
		}
		return v, nil

	case TypeInt64:
		num, ok := decoded.(json.Number)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects an integer number", ErrTypeMismatch, def.Key)
		}
		s := num.String()
		if strings.ContainsAny(s, ".eE") {
			return nil, fmt.Errorf("%w: setting %q expects an integer, got %s", ErrTypeMismatch, def.Key, s)
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: setting %q integer out of range: %v", ErrValidationFailed, def.Key, err)
		}
		return v, nil

	case TypeFloat64:
		num, ok := decoded.(json.Number)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects a JSON number", ErrTypeMismatch, def.Key)
		}
		v, err := strconv.ParseFloat(num.String(), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("%w: setting %q expects a finite number", ErrValidationFailed, def.Key)
		}
		return v, nil

	case TypeDuration:
		s, ok := decoded.(string)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects a duration string (e.g. \"500ms\", \"30s\", \"5m\", \"24h\")", ErrTypeMismatch, def.Key)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, fmt.Errorf("%w: duration for %q cannot be empty", ErrValidationFailed, def.Key)
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid duration %q for %q (expected Go duration such as 500ms, 30s, 5m, 24h)", ErrValidationFailed, s, def.Key)
		}
		return d, nil

	case TypeString:
		s, ok := decoded.(string)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects a JSON string", ErrTypeMismatch, def.Key)
		}
		if containsNUL(s) {
			return nil, fmt.Errorf("%w: setting %q cannot contain NUL characters", ErrValidationFailed, def.Key)
		}
		return s, nil

	case TypeEnum:
		s, ok := decoded.(string)
		if !ok {
			return nil, fmt.Errorf("%w: setting %q expects a JSON string enum value", ErrTypeMismatch, def.Key)
		}
		if containsNUL(s) {
			return nil, fmt.Errorf("%w: setting %q cannot contain NUL characters", ErrValidationFailed, def.Key)
		}
		if !def.hasEnumOption(s) {
			return nil, fmt.Errorf("%w: value %q is not an allowed option for %q", ErrValidationFailed, s, def.Key)
		}
		return s, nil

	default:
		return nil, fmt.Errorf("%w: unsupported setting type %q", ErrInvalidDefinition, def.Type)
	}
}

// JSONValue returns the canonical JSON-serializable representation of value for def.
// Durations are serialized as their Go string form (e.g. "5m0s", "500ms").
func JSONValue(def Definition, value any) any {
	if value == nil {
		return nil
	}
	if def.Type == TypeDuration {
		if d, ok := value.(time.Duration); ok {
			return d.String()
		}
	}
	return value
}

// MarshalValue encodes a normalized Go value into JSON bytes suitable for PostgreSQL jsonb storage.
func MarshalValue(def Definition, value any) ([]byte, error) {
	normalized, err := NormalizeValue(def, value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(JSONValue(def, normalized))
}

// FormatValue returns a concise human-readable string representation of value,
// appending def.Unit when non-empty.
func FormatValue(def Definition, value any) string {
	if value == nil {
		return ""
	}
	var base string
	switch v := value.(type) {
	case bool:
		base = strconv.FormatBool(v)
	case int64:
		base = strconv.FormatInt(v, 10)
	case float64:
		base = strconv.FormatFloat(v, 'f', -1, 64)
	case time.Duration:
		base = v.String()
	case string:
		base = v
	default:
		base = fmt.Sprint(v)
	}
	if def.Unit != "" && base != "" {
		return base + " " + def.Unit
	}
	return base
}

func (d Definition) hasEnumOption(val string) bool {
	for _, opt := range d.Options {
		if opt.Value == val {
			return true
		}
	}
	return false
}

func containsNUL(s string) bool {
	return strings.IndexByte(s, 0) >= 0
}
