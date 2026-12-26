// Package money provides this package.
package money

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Formatter stores Money formatting information.
type Formatter struct {
	Fraction int
	Decimal  string
	Thousand string
	Grapheme string
	Template string
}

// NewFormatter creates new Formatter instance.
func NewFormatter(fraction int, decimal, thousand, grapheme, template string) *Formatter {
	return &Formatter{
		Fraction: fraction,
		Decimal:  decimal,
		Thousand: thousand,
		Grapheme: grapheme,
		Template: template,
	}
}

// Format returns string of formatted integer using given currency template.
func (f *Formatter) Format(amount int64) string {
	// Work with absolute amount value
	sa := strconv.FormatInt(f.abs(amount), 10)

	if len(sa) <= f.Fraction {
		sa = strings.Repeat("0", f.Fraction-len(sa)+1) + sa
	}

	if f.Thousand != "" {
		for i := len(sa) - f.Fraction - 3; i > 0; i -= 3 {
			sa = sa[:i] + f.Thousand + sa[i:]
		}
	}

	if f.Fraction > 0 {
		sa = sa[:len(sa)-f.Fraction] + f.Decimal + sa[len(sa)-f.Fraction:]
	}
	sa = strings.Replace(f.Template, "1", sa, 1)
	sa = strings.Replace(sa, "$", f.Grapheme, 1)

	// Add minus sign for negative amount.
	if amount < 0 {
		sa = "-" + sa
	}

	return sa
}

// FormatBigInt returns string of formatted *big.Int using given currency template.
func (f *Formatter) FormatBigInt(amount *big.Int) string {
	if amount == nil {
		amount = big.NewInt(0)
	}

	negative := amount.Sign() < 0
	absAmount := new(big.Int).Abs(amount)

	sa := absAmount.String()

	if len(sa) <= f.Fraction {
		sa = strings.Repeat("0", f.Fraction-len(sa)+1) + sa
	}

	if f.Thousand != "" {
		for i := len(sa) - f.Fraction - 3; i > 0; i -= 3 {
			sa = sa[:i] + f.Thousand + sa[i:]
		}
	}

	if f.Fraction > 0 {
		sa = sa[:len(sa)-f.Fraction] + f.Decimal + sa[len(sa)-f.Fraction:]
	}
	sa = strings.Replace(f.Template, "1", sa, 1)
	sa = strings.Replace(sa, "$", f.Grapheme, 1)

	if negative {
		sa = "-" + sa
	}

	return sa
}

// FormatCompact returns a compactly formatted string for large monetary values
// with the specified number of decimal places.
// For example:
// - 1,234,567 -> 1.2M (decimals=1)
// - 1,234,567 -> 1.23M (decimals=2)
// - 22,524,232 -> 22.52M (decimals=2)
// - 1,234 -> 1.23K (decimals=2)
// If decimals is not specified (0), defaults to 1 decimal place.
func (f *Formatter) FormatCompact(amount int64, decimals int) string {
	// Default to 1 decimal place if not specified
	if decimals <= 0 {
		decimals = 1
	}
	// Work with absolute amount value
	absAmount := f.abs(amount)
	majorUnits := f.ToMajorUnits(absAmount)

	var value float64
	var suffix string

	switch {
	case majorUnits >= 1_000_000_000: // Billion
		value = majorUnits / 1_000_000_000
		suffix = "B"
	case majorUnits >= 1_000_000: // Million
		value = majorUnits / 1_000_000
		suffix = "M"
	case majorUnits >= 10_000: // Ten Thousand (for 10K+)
		value = majorUnits / 1_000
		suffix = "K"
	case majorUnits >= 1_000: // Thousand
		value = majorUnits / 1_000
		suffix = "K"
	default:
		// For small values, use the standard format
		return f.Format(amount)
	}

	// Format to the specified number of decimal places
	formattedValue := strconv.FormatFloat(value, 'f', decimals, 64)
	if rounded, err := strconv.ParseFloat(formattedValue, 64); err == nil && rounded >= 1_000 && suffix != "B" {
		value /= 1_000
		suffix = nextCompactSuffix(suffix)
		formattedValue = strconv.FormatFloat(value, 'f', decimals, 64)
	}
	// Remove trailing .0 if decimals = 1 and ends with .0
	if decimals == 1 {
		formattedValue = strings.TrimSuffix(formattedValue, ".0")
	}

	// Construct the result
	result := formattedValue + suffix + " " + f.Grapheme

	// Add minus sign for negative amount
	if amount < 0 {
		result = "-" + result
	}

	return result
}

// FormatCompactBigInt returns a compactly formatted string for large *big.Int monetary values.
func (f *Formatter) FormatCompactBigInt(amount *big.Int, decimals int) string {
	if amount == nil {
		amount = big.NewInt(0)
	}
	if decimals <= 0 {
		decimals = 1
	}

	negative := amount.Sign() < 0
	absAmount := new(big.Int).Abs(amount)
	majorUnits := f.ToMajorUnitsBigFloat(absAmount)

	var value *big.Float
	var suffix string

	billion := new(big.Float).SetFloat64(1_000_000_000)
	million := new(big.Float).SetFloat64(1_000_000)
	tenThousand := new(big.Float).SetFloat64(10_000)
	thousand := new(big.Float).SetFloat64(1_000)

	switch {
	case majorUnits.Cmp(billion) >= 0:
		value = new(big.Float).Quo(majorUnits, billion)
		suffix = "B"
	case majorUnits.Cmp(million) >= 0:
		value = new(big.Float).Quo(majorUnits, million)
		suffix = "M"
	case majorUnits.Cmp(tenThousand) >= 0:
		value = new(big.Float).Quo(majorUnits, thousand)
		suffix = "K"
	case majorUnits.Cmp(thousand) >= 0:
		value = new(big.Float).Quo(majorUnits, thousand)
		suffix = "K"
	default:
		return f.FormatBigInt(amount)
	}

	formattedValue := value.Text('f', decimals)
	if rounded, ok := new(big.Float).SetString(formattedValue); ok && rounded.Cmp(thousand) >= 0 && suffix != "B" {
		value.Quo(value, thousand)
		suffix = nextCompactSuffix(suffix)
		formattedValue = value.Text('f', decimals)
	}
	if decimals == 1 {
		formattedValue = strings.TrimSuffix(formattedValue, ".0")
	}

	result := formattedValue + suffix + " " + f.Grapheme

	if negative {
		result = "-" + result
	}

	return result
}

func nextCompactSuffix(suffix string) string {
	if suffix == "K" {
		return "M"
	}
	return "B"
}

// ToMajorUnits returns float64 representing the value in sub units using the currency data
func (f *Formatter) ToMajorUnits(amount int64) float64 {
	if f.Fraction == 0 {
		return float64(amount)
	}

	return float64(amount) / float64(math.Pow10(f.Fraction))
}

// ToMajorUnitsBigFloat returns *big.Float representing the value in major units.
func (f *Formatter) ToMajorUnitsBigFloat(amount *big.Int) *big.Float {
	if amount == nil {
		return new(big.Float)
	}
	bf := new(big.Float).SetInt(amount)
	if f.Fraction == 0 {
		return bf
	}
	divisor := new(big.Float).SetFloat64(math.Pow10(f.Fraction))
	return new(big.Float).Quo(bf, divisor)
}

// abs return absolute value of given integer.
func (f Formatter) abs(amount int64) int64 {
	if amount < 0 {
		return -amount
	}

	return amount
}

// absBigInt return absolute value of given *big.Int.
func (f Formatter) absBigInt(amount *big.Int) *big.Int {
	if amount == nil {
		return big.NewInt(0)
	}
	return new(big.Int).Abs(amount)
}
