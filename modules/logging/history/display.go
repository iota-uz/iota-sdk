package history

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// ChangeDisplay is the change of one object as a reader sees it.
type ChangeDisplay struct {
	Resource string `json:"resource"`
	ID       string `json:"id"`
	// Subject is the object's label, as in Item.Subjects.
	Subject string         `json:"subject"`
	Fields  []FieldDisplay `json:"fields"`
}

// FieldDisplay is the change of one field as a reader sees it.
type FieldDisplay struct {
	Field  string       `json:"field"`
	Label  string       `json:"label"`
	Before ValueDisplay `json:"before"`
	After  ValueDisplay `json:"after"`
}

// ValueDisplay is a field value as a reader sees it. Text is set for a present value; Code keeps the
// stored value when Text is its translation.
type ValueDisplay struct {
	State fielddiff.State `json:"state"`
	Text  string          `json:"text,omitempty"`
	Code  string          `json:"code,omitempty"`
}

func displayValue(ctx context.Context, field Field, v fielddiff.FieldValue) ValueDisplay {
	if v.State != fielddiff.StateValue {
		return ValueDisplay{State: v.State}
	}
	if text, ok := formatTyped(ctx, field.Type, v); ok {
		return ValueDisplay{State: v.State, Text: text}
	}
	text := FormatValue(v)
	code, scalar := scalarCode(v)
	if !scalar {
		return ValueDisplay{State: v.State, Text: text}
	}
	if translated := translateValue(ctx, field, code); translated != "" && translated != code {
		return ValueDisplay{State: v.State, Text: translated, Code: code}
	}
	return ValueDisplay{State: v.State, Text: text}
}

// translateValue returns the reader-facing text of a stored code, or "" when the field declares none for it.
func translateValue(ctx context.Context, field Field, code string) string {
	if field.ValueLabel != nil {
		if text := strings.TrimSpace(field.ValueLabel(ctx, code)); text != "" {
			return text
		}
	}
	if field.ValueKeyPrefix != "" && code != "" {
		if text, ok := intl.T(ctx, field.ValueKeyPrefix+"."+code); ok && text != "" {
			return text
		}
	}
	return ""
}

// scalarCode is the code form of a string, number or boolean value.
func scalarCode(v fielddiff.FieldValue) (string, bool) {
	value, err := decode(v.Value)
	if err != nil {
		return "", false
	}
	switch value := value.(type) {
	case string:
		return value, true
	case bool, json.Number:
		return string(bytes.TrimSpace(v.Value)), true
	}
	return "", false
}

// FormatValue renders a present field value for reading: strings as they are, money as
// "<amount> <currency>", null as "—".
func FormatValue(v fielddiff.FieldValue) string {
	value, err := decode(v.Value)
	if err != nil {
		return string(v.Value)
	}
	switch value := value.(type) {
	case nil:
		return "—"
	case string:
		return value
	case bool, json.Number:
		return string(v.Value)
	case map[string]any:
		if amount, ok := value["amount"].(string); ok {
			currency, _ := value["currency"].(string)
			return amount + " " + currency
		}
	}
	return string(v.Value)
}

// formatTyped renders a date, a time, a decimal or money the way the reader's locale writes it. It is
// false for other types and for a value that does not fit its type, which are shown as stored.
func formatTyped(ctx context.Context, t ValueType, v fielddiff.FieldValue) (string, bool) {
	value, err := decode(v.Value)
	if err != nil {
		return "", false
	}
	switch t {
	case ValueDate:
		if s, ok := value.(string); ok {
			if day, err := time.Parse(time.DateOnly, s); err == nil {
				return composables.FormatDate(ctx, day), true
			}
		}
	case ValueDateTime:
		if s, ok := value.(string); ok {
			if at, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return composables.FormatDateTime(ctx, at)
			}
		}
	case ValueDecimal:
		if s, ok := value.(string); ok && decimalPattern.MatchString(s) {
			return formatDecimal(ctx, s), true
		}
	case ValueMoney:
		money, _ := value.(map[string]any)
		amount, _ := money["amount"].(string)
		currency, _ := money["currency"].(string)
		if currency != "" && decimalPattern.MatchString(amount) {
			return formatDecimal(ctx, amount) + "\u00a0" + intl.TWithDefault(ctx, "BusinessHistory.Currencies."+currency, currency), true
		}
	case ValueString, ValueInteger, ValueBoolean:
	}
	return "", false
}

// formatDecimal groups the digits of an exact decimal without going through a float: "1 234,50" in
// Russian and Uzbek, "1.234,50" in Portuguese, "1,234.50" elsewhere.
func formatDecimal(ctx context.Context, s string) string {
	separator, point := ",", "."
	if locale, ok := intl.UseLocale(ctx); ok {
		switch base, _ := locale.Base(); base.String() {
		case "ru", "uz":
			separator, point = "\u00a0", ","
		case "pt":
			separator, point = ".", ","
		}
	}
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "−", s[1:]
	}
	whole, fraction, hasFraction := strings.Cut(s, ".")
	var out strings.Builder
	out.WriteString(sign)
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			out.WriteString(separator)
		}
		out.WriteRune(digit)
	}
	if hasFraction {
		out.WriteString(point + fraction)
	}
	return out.String()
}

func decode(raw json.RawMessage) (any, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err := decoder.Decode(&value)
	return value, err
}
