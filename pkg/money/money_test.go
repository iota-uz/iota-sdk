package money

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	m := New(1, EUR)

	if m.Amount() != 1 {
		t.Errorf("Expected %d got %d", 1, m.Amount())
	}

	if m.currency.Code != EUR {
		t.Errorf("Expected currency %s got %s", EUR, m.currency.Code)
	}

	m = New(-100, EUR)

	if m.Amount() != -100 {
		t.Errorf("Expected %d got %d", -100, m.Amount())
	}
}

func TestNew_WithUnregisteredCurrency(t *testing.T) {
	const currencyFooCode = "FOO"
	const expectedAmount = 100
	const expectedDisplay = "1.00FOO"

	m := New(100, currencyFooCode)

	if m.Amount() != expectedAmount {
		t.Errorf("Expected amount %d got %d", expectedAmount, m.Amount())
	}

	if m.currency.Code != currencyFooCode {
		t.Errorf("Expected currency code %s got %s", currencyFooCode, m.currency.Code)
	}

	if m.Display() != expectedDisplay {
		t.Errorf("Expected display %s got %s", expectedDisplay, m.Display())
	}
}

func TestCurrency(t *testing.T) {
	code := "MOCK"
	decimals := 5
	AddCurrency(code, "M$", "1 $", ".", ",", decimals)
	m := New(1, code)
	c := m.Currency().Code
	if c != code {
		t.Errorf("Expected %s got %s", code, c)
	}
	f := m.Currency().Fraction
	if f != decimals {
		t.Errorf("Expected %d got %d", decimals, f)
	}
}

func TestMoney_SameCurrency(t *testing.T) {
	m := New(0, EUR)
	om := New(0, USD)

	if m.SameCurrency(om) {
		t.Errorf("Expected %s not to be same as %s", m.currency.Code, om.currency.Code)
	}

	om = New(0, EUR)

	if !m.SameCurrency(om) {
		t.Errorf("Expected %s to be same as %s", m.currency.Code, om.currency.Code)
	}
}

func TestMoney_Equals(t *testing.T) {
	m := New(0, EUR)
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, false},
		{0, true},
		{1, false},
	}

	for _, tc := range tcs {
		om := New(tc.amount, EUR)
		r, err := m.Equals(om)

		if err != nil || r != tc.expected {
			t.Errorf("Expected %d Equals %d == %t got %t", m.Amount(),
				om.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_Equals_DifferentCurrencies(t *testing.T) {
	t.Parallel()

	eur := New(0, EUR)
	usd := New(0, USD)

	_, err := eur.Equals(usd)
	if err == nil || !errors.Is(ErrCurrencyMismatch, err) {
		t.Errorf("Expected Equals to return %q, got %v", ErrCurrencyMismatch.Error(), err)
	}
}

func TestMoney_GreaterThan(t *testing.T) {
	m := New(0, EUR)
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, true},
		{0, false},
		{1, false},
	}

	for _, tc := range tcs {
		om := New(tc.amount, EUR)
		r, err := m.GreaterThan(om)

		if err != nil || r != tc.expected {
			t.Errorf("Expected %d Greater Than %d == %t got %t", m.Amount(),
				om.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_GreaterThanOrEqual(t *testing.T) {
	m := New(0, EUR)
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, true},
		{0, true},
		{1, false},
	}

	for _, tc := range tcs {
		om := New(tc.amount, EUR)
		r, err := m.GreaterThanOrEqual(om)

		if err != nil || r != tc.expected {
			t.Errorf("Expected %d Equals Or Greater Than %d == %t got %t", m.Amount(),
				om.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_LessThan(t *testing.T) {
	m := New(0, EUR)
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, false},
		{0, false},
		{1, true},
	}

	for _, tc := range tcs {
		om := New(tc.amount, EUR)
		r, err := m.LessThan(om)

		if err != nil || r != tc.expected {
			t.Errorf("Expected %d Less Than %d == %t got %t", m.Amount(),
				om.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_LessThanOrEqual(t *testing.T) {
	m := New(0, EUR)
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, false},
		{0, true},
		{1, true},
	}

	for _, tc := range tcs {
		om := New(tc.amount, EUR)
		r, err := m.LessThanOrEqual(om)

		if err != nil || r != tc.expected {
			t.Errorf("Expected %d Equal Or Less Than %d == %t got %t", m.Amount(),
				om.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_IsZero(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, false},
		{0, true},
		{1, false},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.IsZero()

		if r != tc.expected {
			t.Errorf("Expected %d to be zero == %t got %t", m.Amount(), tc.expected, r)
		}
	}
}

func TestMoney_IsNegative(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, true},
		{0, false},
		{1, false},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.IsNegative()

		if r != tc.expected {
			t.Errorf("Expected %d to be negative == %t got %t", m.Amount(),
				tc.expected, r)
		}
	}
}

func TestMoney_IsPositive(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected bool
	}{
		{-1, false},
		{0, false},
		{1, true},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.IsPositive()

		if r != tc.expected {
			t.Errorf("Expected %d to be positive == %t got %t", m.Amount(),
				tc.expected, r)
		}
	}
}

func TestMoney_Absolute(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected int64
	}{
		{-1, 1},
		{0, 0},
		{1, 1},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.Absolute().Amount()

		if r != tc.expected {
			t.Errorf("Expected absolute %d to be %d got %d", m.Amount(),
				tc.expected, r)
		}
	}
}

func TestMoney_Negative(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected int64
	}{
		{-1, -1},
		{0, -0},
		{1, -1},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.Negative().Amount()

		if r != tc.expected {
			t.Errorf("Expected absolute %d to be %d got %d", m.Amount(),
				tc.expected, r)
		}
	}
}

func TestMoney_Add(t *testing.T) {
	tcs := []struct {
		amount1  int64
		amount2  int64
		expected int64
	}{
		{5, 5, 10},
		{10, 5, 15},
		{1, -1, 0},
	}

	for _, tc := range tcs {
		m := New(tc.amount1, EUR)
		om := New(tc.amount2, EUR)
		r, err := m.Add(om)
		if err != nil {
			t.Error(err)
		}

		if r.Amount() != tc.expected {
			t.Errorf("Expected %d + %d = %d got %d", tc.amount1, tc.amount2,
				tc.expected, r.Amount())
		}
	}
}

func TestMoney_Add2(t *testing.T) {
	m := New(100, EUR)
	dm := New(100, GBP)
	r, err := m.Add(dm)

	if r != nil || err == nil {
		t.Error("Expected err")
	}
}

func TestMoney_Add3(t *testing.T) {
	tcs := []struct {
		amount1  int64
		amount2  int64
		amount3  int64
		expected int64
	}{
		{5, 5, 3, 13},
		{10, 5, 4, 19},
		{1, -1, 2, 2},
		{3, -1, -4, -2},
	}

	for _, tc := range tcs {
		mon1 := New(tc.amount1, EUR)
		mon2 := New(tc.amount2, EUR)
		mon3 := New(tc.amount3, EUR)
		r, err := mon1.Add(mon2, mon3)

		if err != nil {
			t.Error(err)
		}

		if r.Amount() != tc.expected {
			t.Errorf("Expected %d + %d + %d = %d got %d", tc.amount1, tc.amount2, tc.amount3,
				tc.expected, r.Amount())
		}
	}
}

func TestMoney_Add4(t *testing.T) {
	m := New(100, EUR)
	r, err := m.Add()

	if err != nil {
		t.Error(err)
	}

	if r.Amount() != 100 {
		t.Error("Expected amount to be 100")
	}
}

func TestMoney_Subtract(t *testing.T) {
	tcs := []struct {
		amount1  int64
		amount2  int64
		expected int64
	}{
		{5, 5, 0},
		{10, 5, 5},
		{1, -1, 2},
	}

	for _, tc := range tcs {
		m := New(tc.amount1, EUR)
		om := New(tc.amount2, EUR)
		r, err := m.Subtract(om)
		if err != nil {
			t.Error(err)
		}

		if r.Amount() != tc.expected {
			t.Errorf("Expected %d - %d = %d got %d", tc.amount1, tc.amount2,
				tc.expected, r.Amount())
		}
	}
}

func TestMoney_Subtract2(t *testing.T) {
	m := New(100, EUR)
	dm := New(100, GBP)
	r, err := m.Subtract(dm)

	if r != nil || err == nil {
		t.Error("Expected err")
	}
}

func TestMoney_Subtract3(t *testing.T) {
	tcs := []struct {
		amount1  int64
		amount2  int64
		amount3  int64
		expected int64
	}{
		{5, 5, 3, -3},
		{10, -5, 4, 11},
		{1, -1, 2, 0},
		{7, 1, -4, 10},
	}

	for _, tc := range tcs {
		mon1 := New(tc.amount1, EUR)
		mon2 := New(tc.amount2, EUR)
		mon3 := New(tc.amount3, EUR)
		r, err := mon1.Subtract(mon2, mon3)

		if err != nil {
			t.Error(err)
		}

		if r.Amount() != tc.expected {
			t.Errorf("Expected (%d) - (%d) - (%d) = %d got %d", tc.amount1, tc.amount2, tc.amount3,
				tc.expected, r.Amount())
		}
	}
}

func TestMoney_Subtract4(t *testing.T) {
	m := New(100, EUR)
	r, err := m.Subtract()

	if err != nil {
		t.Error(err)
	}

	if r.Amount() != 100 {
		t.Error("Expected amount to be 100")
	}
}

func TestMoney_Multiply(t *testing.T) {
	tcs := []struct {
		amount     int64
		multiplier int64
		expected   int64
	}{
		{5, 5, 25},
		{10, 5, 50},
		{1, -1, -1},
		{1, 0, 0},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.Multiply(tc.multiplier).Amount()

		if r != tc.expected {
			t.Errorf("Expected %d * %d = %d got %d", tc.amount, tc.multiplier, tc.expected, r)
		}
	}
}

func TestMoney_Multiply2(t *testing.T) {
	tcs := []struct {
		amount1  int64
		amount2  int64
		amount3  int64
		expected int64
	}{
		{5, 5, 5, 125},
		{10, 5, -3, -150},
		{1, -1, 6, -6},
		{1, 0, 2, 0},
	}

	for _, tc := range tcs {
		mon1 := New(tc.amount1, EUR)
		r := mon1.Multiply(tc.amount2, tc.amount3)

		if r.Amount() != tc.expected {
			t.Errorf("Expected %d * %d * %d = %d got %d", tc.amount1, tc.amount2, tc.amount3, tc.expected, r.Amount())
		}
	}
}

func TestMoney_Round(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected int64
	}{
		{125, 100},
		{175, 200},
		{349, 300},
		{351, 400},
		{0, 0},
		{-1, 0},
		{-75, -100},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		r := m.Round().Amount()

		if r != tc.expected {
			t.Errorf("Expected rounded %d to be %d got %d", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_RoundWithExponential(t *testing.T) {
	tcs := []struct {
		amount   int64
		expected int64
	}{
		{12555, 13000},
	}

	for _, tc := range tcs {
		AddCurrency("CUR", "*", "$1", ".", ",", 3)
		m := New(tc.amount, "CUR")
		r := m.Round().Amount()

		if r != tc.expected {
			t.Errorf("Expected rounded %d to be %d got %d", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_Split(t *testing.T) {
	tcs := []struct {
		amount   int64
		split    int
		expected []int64
	}{
		{100, 3, []int64{34, 33, 33}},
		{100, 4, []int64{25, 25, 25, 25}},
		{5, 3, []int64{2, 2, 1}},
		{-101, 4, []int64{-26, -25, -25, -25}},
		{-101, 4, []int64{-26, -25, -25, -25}},
		{-2, 3, []int64{-1, -1, 0}},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		split, _ := m.Split(tc.split)
		rs := make([]int64, 0, len(tc.expected))

		for _, party := range split {
			rs = append(rs, party.Amount())
		}

		if !reflect.DeepEqual(tc.expected, rs) {
			t.Errorf("Expected split of %d to be %v got %v", tc.amount, tc.expected, rs)
		}
	}
}

func TestMoney_Split2(t *testing.T) {
	m := New(100, EUR)
	r, err := m.Split(-10)

	if r != nil || err == nil {
		t.Error("Expected err")
	}
}

func TestMoney_Allocate(t *testing.T) {
	tcs := []struct {
		amount   int64
		ratios   []int
		expected []int64
	}{
		{100, []int{50, 50}, []int64{50, 50}},
		{100, []int{30, 30, 30}, []int64{34, 33, 33}},
		{200, []int{25, 25, 50}, []int64{50, 50, 100}},
		{5, []int{50, 25, 25}, []int64{3, 1, 1}},
		{0, []int{0, 0, 0, 0}, []int64{0, 0, 0, 0}},
		{0, []int{50, 10}, []int64{0, 0}},
		{10, []int{0, 100}, []int64{0, 10}},
		{10, []int{0, 0}, []int64{0, 0}},
		{-100, []int{30, 30, 30}, []int64{-34, -33, -33}},
		{-5, []int{50, 25, 25}, []int64{-3, -1, -1}},
		{-11, []int{50, 50, 0}, []int64{-6, -5, 0}},
	}

	for _, tc := range tcs {
		m := New(tc.amount, EUR)
		split, _ := m.Allocate(tc.ratios...)
		rs := make([]int64, 0, len(tc.expected))

		for _, party := range split {
			rs = append(rs, party.Amount())
		}

		if !reflect.DeepEqual(tc.expected, rs) {
			t.Errorf("Expected allocation of %d for ratios %v to be %v got %v", tc.amount, tc.ratios,
				tc.expected, rs)
		}
	}
}

func TestMoney_Allocate2(t *testing.T) {
	m := New(100, EUR)
	r, err := m.Allocate()

	if r != nil || err == nil {
		t.Error("Expected err")
	}
}

func TestAllocateOverflow(t *testing.T) {
	m := New(math.MaxInt64, EUR)
	_, err := m.Allocate(math.MaxInt, 1)
	if err == nil {
		t.Fatalf("expected an error, but got nil")
	}

	expectedErrorMessage := "sum of given ratios exceeds max int"
	if err.Error() != expectedErrorMessage {
		t.Fatalf("expected error message %q, but got %q", expectedErrorMessage, err.Error())
	}
}

func TestMoney_Format(t *testing.T) {
	tcs := []struct {
		amount   int64
		code     string
		expected string
	}{
		{100, GBP, "£1.00"},
	}

	for _, tc := range tcs {
		m := New(tc.amount, tc.code)
		r := m.Display()

		if r != tc.expected {
			t.Errorf("Expected formatted %d to be %s got %s", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_Display(t *testing.T) {
	tcs := []struct {
		amount   int64
		code     string
		expected string
	}{
		{100, AED, "1.00 .\u062f.\u0625"},
		{1, USD, "$0.01"},
	}

	for _, tc := range tcs {
		m := New(tc.amount, tc.code)
		r := m.Display()

		if r != tc.expected {
			t.Errorf("Expected formatted %d to be %s got %s", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_AsMajorUnits(t *testing.T) {
	tcs := []struct {
		amount   int64
		code     string
		expected float64
	}{
		{100, AED, 1.00},
		{1, USD, 0.01},
	}

	for _, tc := range tcs {
		m := New(tc.amount, tc.code)
		r := m.AsMajorUnits()

		if r != tc.expected {
			t.Errorf("Expected value as major units of %d to be %f got %f", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_Allocate3(t *testing.T) {
	pound := New(100, GBP)
	parties, err := pound.Allocate(33, 33, 33)
	if err != nil {
		t.Error(err)
	}

	if parties[0].Display() != "£0.34" {
		t.Errorf("Expected %s got %s", "£0.34", parties[0].Display())
	}

	if parties[1].Display() != "£0.33" {
		t.Errorf("Expected %s got %s", "£0.33", parties[1].Display())
	}

	if parties[2].Display() != "£0.33" {
		t.Errorf("Expected %s got %s", "£0.33", parties[2].Display())
	}
}

func TestMoney_Comparison(t *testing.T) {
	pound := New(100, GBP)
	twoPounds := New(200, GBP)
	twoEuros := New(200, EUR)

	if r, err := pound.GreaterThan(twoPounds); err != nil || r {
		t.Errorf("Expected %d Greater Than %d == %t got %t", pound.Amount(),
			twoPounds.Amount(), false, r)
	}

	if r, err := pound.LessThan(twoPounds); err != nil || !r {
		t.Errorf("Expected %d Less Than %d == %t got %t", pound.Amount(),
			twoPounds.Amount(), true, r)
	}

	if r, err := pound.LessThan(twoEuros); err == nil || r {
		t.Error("Expected err")
	}

	if r, err := pound.GreaterThan(twoEuros); err == nil || r {
		t.Error("Expected err")
	}

	if r, err := pound.Equals(twoEuros); err == nil || r {
		t.Error("Expected err")
	}

	if r, err := pound.LessThanOrEqual(twoEuros); err == nil || r {
		t.Error("Expected err")
	}

	if r, err := pound.GreaterThanOrEqual(twoEuros); err == nil || r {
		t.Error("Expected err")
	}

	if r, err := twoPounds.Compare(pound); r != 1 && err != nil {
		t.Errorf("Expected %d Greater Than %d == %d got %d", pound.Amount(),
			twoPounds.Amount(), 1, r)
	}

	if r, err := pound.Compare(twoPounds); r != -1 && err != nil {
		t.Errorf("Expected %d Less Than %d == %d got %d", pound.Amount(),
			twoPounds.Amount(), -1, r)
	}

	if _, err := pound.Compare(twoEuros); err != ErrCurrencyMismatch {
		t.Error("Expected err")
	}

	anotherTwoEuros := New(200, EUR)
	if r, err := twoEuros.Compare(anotherTwoEuros); r != 0 && err != nil {
		t.Errorf("Expected %d Equals to %d == %d got %d", anotherTwoEuros.Amount(),
			twoEuros.Amount(), 0, r)
	}
}

func TestMoney_Currency(t *testing.T) {
	pound := New(100, GBP)

	if pound.Currency().Code != GBP {
		t.Errorf("Expected %s got %s", GBP, pound.Currency().Code)
	}
}

func TestMoney_Amount(t *testing.T) {
	pound := New(100, GBP)

	if pound.Amount() != 100 {
		t.Errorf("Expected %d got %d", 100, pound.Amount())
	}
}

func TestNewFromFloat(t *testing.T) {
	m := NewFromFloat(12.34, EUR)

	if m.Amount() != 1234 {
		t.Errorf("Expected %d got %d", 1234, m.Amount())
	}

	if m.currency.Code != EUR {
		t.Errorf("Expected currency %s got %s", EUR, m.currency.Code)
	}

	m = NewFromFloat(12.34, "eur")

	if m.Amount() != 1234 {
		t.Errorf("Expected %d got %d", 1234, m.Amount())
	}

	if m.currency.Code != EUR {
		t.Errorf("Expected currency %s got %s", EUR, m.currency.Code)
	}

	m = NewFromFloat(-0.125, EUR)

	if m.Amount() != -13 {
		t.Errorf("Expected %d got %d", -13, m.Amount())
	}
}

func TestNewFromFloat_WithUnregisteredCurrency(t *testing.T) {
	const currencyFooCode = "FOO"
	const expectedAmount = 1234
	const expectedDisplay = "12.34FOO"

	m := NewFromFloat(12.34, currencyFooCode)

	if m.Amount() != expectedAmount {
		t.Errorf("Expected amount %d got %d", expectedAmount, m.Amount())
	}

	if m.currency.Code != currencyFooCode {
		t.Errorf("Expected currency code %s got %s", currencyFooCode, m.currency.Code)
	}

	if m.Display() != expectedDisplay {
		t.Errorf("Expected display %s got %s", expectedDisplay, m.Display())
	}
}

func TestDefaultMarshal(t *testing.T) {
	given := New(12345, IQD)
	expected := `{"amount":12345,"currency":"IQD"}`

	b, err := json.Marshal(given)
	if err != nil {
		t.Error(err)
	}

	if string(b) != expected {
		t.Errorf("Expected %s got %s", expected, string(b))
	}

	given = &Money{}
	expected = `{"amount":0,"currency":""}`

	b, err = json.Marshal(given)
	if err != nil {
		t.Error(err)
	}

	if string(b) != expected {
		t.Errorf("Expected %s got %s", expected, string(b))
	}
}

func TestCustomMarshal(t *testing.T) {
	given := New(12345, IQD)
	expected := `{"amount":12345,"currency_code":"IQD","currency_fraction":3}`
	MarshalJSON = func(m Money) ([]byte, error) {
		buff := bytes.NewBufferString(fmt.Sprintf(`{"amount": %d, "currency_code": "%s", "currency_fraction": %d}`, m.Amount(), m.Currency().Code, m.Currency().Fraction))
		return buff.Bytes(), nil
	}

	b, err := json.Marshal(given)
	if err != nil {
		t.Error(err)
	}

	if string(b) != expected {
		t.Errorf("Expected %s got %s", expected, string(b))
	}
}

func TestDefaultUnmarshal(t *testing.T) {
	// Reset to default after TestCustomMarshal may have changed it
	MarshalJSON = defaultMarshalJSON
	UnmarshalJSON = defaultUnmarshalJSON

	given := `{"amount": 10012, "currency":"USD"}`
	expected := "$100.12"
	var m Money
	err := json.Unmarshal([]byte(given), &m)
	if err != nil {
		t.Error(err)
	}

	if m.Display() != expected {
		t.Errorf("Expected %s got %s", expected, m.Display())
	}

	given = `{"amount": 0, "currency":""}`
	err = json.Unmarshal([]byte(given), &m)
	if err != nil {
		t.Error(err)
	}

	if m != (Money{}) {
		t.Errorf("Expected zero value, got %+v", m)
	}

	given = `{}`
	err = json.Unmarshal([]byte(given), &m)
	if err != nil {
		t.Error(err)
	}

	if m != (Money{}) {
		t.Errorf("Expected zero value, got %+v", m)
	}

	given = `{"amount": "foo", "currency": "USD"}`
	err = json.Unmarshal([]byte(given), &m)
	if !errors.Is(err, ErrInvalidJSONUnmarshal) {
		t.Errorf("Expected ErrInvalidJSONUnmarshal, got %+v", err)
	}

	given = `{"amount": 1234, "currency": 1234}`
	err = json.Unmarshal([]byte(given), &m)
	if !errors.Is(err, ErrInvalidJSONUnmarshal) {
		t.Errorf("Expected ErrInvalidJSONUnmarshal, got %+v", err)
	}
}

func TestCustomUnmarshal(t *testing.T) {
	given := `{"amount": 10012, "currency_code":"USD", "currency_fraction":2}`
	expected := "$100.12"
	UnmarshalJSON = func(m *Money, b []byte) error {
		data := make(map[string]interface{})
		err := json.Unmarshal(b, &data)
		if err != nil {
			return err
		}
		ref := New(int64(data["amount"].(float64)), data["currency_code"].(string))
		*m = *ref
		return nil
	}

	var m Money
	err := json.Unmarshal([]byte(given), &m)
	if err != nil {
		t.Error(err)
	}

	if m.Display() != expected {
		t.Errorf("Expected %s got %s", expected, m.Display())
	}
}

func TestMoney_DisplayWithSpaces(t *testing.T) {
	tcs := []struct {
		amount   int64
		code     string
		expected string
	}{
		{566666, USDSPACE, "$5 666.66"},   // Space-separated thousands
		{100, USDSPACE, "$1.00"},          // No thousands separator needed
		{1000, USDSPACE, "$10.00"},        // No thousands separator needed
		{100000, USDSPACE, "$1 000.00"},   // Space separator
		{1234567, USDSPACE, "$12 345.67"}, // Multiple space separators
		{-566666, USDSPACE, "-$5 666.66"}, // Negative numbers
		{0, USDSPACE, "$0.00"},            // Zero
		{1, USDSPACE, "$0.01"},            // Small amounts
	}

	for _, tc := range tcs {
		m := New(tc.amount, tc.code)
		r := m.Display()

		if r != tc.expected {
			t.Errorf("Expected formatted %d with %s to be %s got %s", tc.amount, tc.code, tc.expected, r)
		}
	}
}

func TestMoney_USDSpace_BackwardCompatibility(t *testing.T) {
	// Test that regular USD still uses comma separators
	usdAmount := int64(566666)
	usdMoney := New(usdAmount, USD)
	expectedUSD := "$5,666.66"
	actualUSD := usdMoney.Display()

	if actualUSD != expectedUSD {
		t.Errorf("Expected USD to use comma separator: %s, got: %s", expectedUSD, actualUSD)
	}

	// Test that USDSPACE uses space separators
	usdSpaceMoney := New(usdAmount, USDSPACE)
	expectedUSDSpace := "$5 666.66"
	actualUSDSpace := usdSpaceMoney.Display()

	if actualUSDSpace != expectedUSDSpace {
		t.Errorf("Expected USDSPACE to use space separator: %s, got: %s", expectedUSDSpace, actualUSDSpace)
	}
}

func TestMoney_USDSpace_FloatConstructor(t *testing.T) {
	tcs := []struct {
		amount   float64
		expected string
	}{
		{5666.66, "$5 666.66"},
		{1.00, "$1.00"},
		{10.50, "$10.50"},
		{1000.75, "$1 000.75"},
		{12345.67, "$12 345.67"},
		{-5666.66, "-$5 666.66"},
		{0.01, "$0.01"},
	}

	for _, tc := range tcs {
		m := NewFromFloat(tc.amount, USDSPACE)
		r := m.Display()

		if r != tc.expected {
			t.Errorf("Expected NewFromFloat(%f, USDSPACE) to be %s got %s", tc.amount, tc.expected, r)
		}
	}
}

func TestMoney_USDSpace_Operations(t *testing.T) {
	// Test arithmetic operations work correctly with USDSPACE
	m1 := NewFromFloat(1000.50, USDSPACE)
	m2 := NewFromFloat(500.25, USDSPACE)

	// Addition
	sum, err := m1.Add(m2)
	if err != nil {
		t.Errorf("Addition failed: %v", err)
	}
	expectedSum := "$1 500.75"
	if sum.Display() != expectedSum {
		t.Errorf("Expected sum to be %s, got %s", expectedSum, sum.Display())
	}

	// Subtraction
	diff, err := m1.Subtract(m2)
	if err != nil {
		t.Errorf("Subtraction failed: %v", err)
	}
	expectedDiff := "$500.25"
	if diff.Display() != expectedDiff {
		t.Errorf("Expected difference to be %s, got %s", expectedDiff, diff.Display())
	}

	// Multiplication
	mult := m1.Multiply(2)
	expectedMult := "$2 001.00"
	if mult.Display() != expectedMult {
		t.Errorf("Expected multiplication result to be %s, got %s", expectedMult, mult.Display())
	}
}

func TestMoney_USDSpace_CompactDisplay(t *testing.T) {
	tcs := []struct {
		amount   int64
		decimals int
		expected string
	}{
		{123456700, 1, "1.2M $"},    // 1,234,567.00 -> 1.2M $
		{123456700, 2, "1.23M $"},   // 1,234,567.00 -> 1.23M $
		{2252423200, 2, "22.52M $"}, // 22,524,232.00 -> 22.52M $
		{123400, 2, "1.23K $"},      // 1,234.00 -> 1.23K $
		{50000, 1, "$500.00"},       // Uses regular format for smaller amounts
	}

	for _, tc := range tcs {
		m := New(tc.amount, USDSPACE)
		r := m.DisplayCompact(tc.decimals)

		if r != tc.expected {
			t.Errorf("Expected compact format of %d to be %s got %s", tc.amount, tc.expected, r)
		}
	}
}

// --- New big.Int tests ---

func TestMoney_BigInt_Construction(t *testing.T) {
	t.Run("NewFromBigInt stores copy", func(t *testing.T) {
		bi := setBigInt("38499843389614000000")
		m := NewFromBigInt(bi, UZS)
		require.Equal(t, 0, m.BigAmount().Cmp(bi), "expected BigAmount to equal %s", bi)

		// Verify it's a copy
		bi.SetInt64(0)
		assert.NotEqual(t, 0, m.BigAmount().Sign(), "NewFromBigInt should store a copy, not a reference")
	})

	t.Run("NewFromBigInt nil safety", func(t *testing.T) {
		m := NewFromBigInt(nil, EUR)
		assert.Equal(t, int64(0), m.Amount())
	})

	t.Run("NewFromFloat large value no overflow", func(t *testing.T) {
		m := NewFromFloat(384998433896140.00, UZS)
		expected := setBigInt("38499843389614000")
		assert.Equal(t, 0, m.BigAmount().Cmp(expected), "expected %s, got %s", expected, m.BigAmount())
	})

	t.Run("NewFromFloat real-world QANOT SHARQ", func(t *testing.T) {
		m := NewFromFloat(3849984338961.40, UZS)
		assert.True(t, m.IsPositive(), "expected positive value for large UZS amount")
	})

	t.Run("Amount returns int64 when fits", func(t *testing.T) {
		m := New(42, EUR)
		assert.Equal(t, int64(42), m.Amount())
	})

	t.Run("Amount returns MaxInt64 on overflow", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("99999999999999999999"), EUR)
		assert.Equal(t, int64(math.MaxInt64), m.Amount())
	})

	t.Run("Amount returns MinInt64 on negative overflow", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("-99999999999999999999"), EUR)
		assert.Equal(t, int64(math.MinInt64), m.Amount())
	})

	t.Run("Amount nil returns zero", func(t *testing.T) {
		m := &Money{}
		assert.Equal(t, int64(0), m.Amount())
	})

	t.Run("BigAmount exact value", func(t *testing.T) {
		bi := setBigInt("38499843389614000000")
		m := NewFromBigInt(bi, UZS)
		assert.Equal(t, 0, m.BigAmount().Cmp(bi))
	})

	t.Run("BigAmount nil safety", func(t *testing.T) {
		m := &Money{}
		result := m.BigAmount()
		require.NotNil(t, result, "BigAmount should not return nil for zero-value Money")
		assert.Equal(t, 0, result.Sign())
	})

	t.Run("BigAmount returns copy", func(t *testing.T) {
		m := New(100, EUR)
		a := m.BigAmount()
		a.SetInt64(999)
		assert.Equal(t, int64(100), m.Amount(), "BigAmount should return a copy")
	})
}

func TestMoney_BigInt_Arithmetic(t *testing.T) {
	t.Run("Add big values", func(t *testing.T) {
		m1 := NewFromBigInt(setBigInt("99999999999999999999"), EUR)
		m2 := NewFromBigInt(big.NewInt(1), EUR)
		r, err := m1.Add(m2)
		require.NoError(t, err)
		assert.Equal(t, 0, r.BigAmount().Cmp(setBigInt("100000000000000000000")))
	})

	t.Run("Subtract big values", func(t *testing.T) {
		m1 := NewFromBigInt(setBigInt("100000000000000000000"), EUR)
		m2 := NewFromBigInt(big.NewInt(1), EUR)
		r, err := m1.Subtract(m2)
		require.NoError(t, err)
		assert.Equal(t, 0, r.BigAmount().Cmp(setBigInt("99999999999999999999")))
	})

	t.Run("Multiply big values", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("10000000000000000000"), EUR)
		r := m.Multiply(10)
		assert.Equal(t, 0, r.BigAmount().Cmp(setBigInt("100000000000000000000")))
	})

	t.Run("Multiply overflow int64 still correct", func(t *testing.T) {
		m := New(math.MaxInt64, EUR)
		r := m.Multiply(2)
		expected := new(big.Int).Mul(big.NewInt(math.MaxInt64), big.NewInt(2))
		assert.Equal(t, 0, r.BigAmount().Cmp(expected))
	})

	t.Run("Multiply panic on empty", func(t *testing.T) {
		assert.Panics(t, func() {
			New(100, EUR).Multiply()
		})
	})

	t.Run("Split big values sums to original", func(t *testing.T) {
		bi := setBigInt("100000000000000000001")
		m := NewFromBigInt(bi, EUR)
		parts, err := m.Split(3)
		require.NoError(t, err)

		total := big.NewInt(0)
		for _, p := range parts {
			total.Add(total, p.BigAmount())
		}
		assert.Equal(t, 0, total.Cmp(bi), "sum of split parts %s != original %s", total, bi)
	})

	t.Run("Allocate big values sums to original", func(t *testing.T) {
		bi := setBigInt("100000000000000000001")
		m := NewFromBigInt(bi, EUR)
		parts, err := m.Allocate(50, 50)
		require.NoError(t, err)

		total := big.NewInt(0)
		for _, p := range parts {
			total.Add(total, p.BigAmount())
		}
		assert.Equal(t, 0, total.Cmp(bi), "sum of allocated parts %s != original %s", total, bi)
	})

	t.Run("allocate negative ratio", func(t *testing.T) {
		m := New(100, EUR)
		_, err := m.Allocate(-1)
		assert.Error(t, err)
	})
}

func TestMoney_BigInt_Comparison(t *testing.T) {
	small := setBigInt("99999999999999999999")
	large := setBigInt("100000000000000000000")

	t.Run("Compare", func(t *testing.T) {
		r, err := NewFromBigInt(small, EUR).Compare(NewFromBigInt(large, EUR))
		require.NoError(t, err)
		assert.Equal(t, -1, r)
	})

	t.Run("Equals", func(t *testing.T) {
		eq, err := NewFromBigInt(small, EUR).Equals(NewFromBigInt(new(big.Int).Set(small), EUR))
		require.NoError(t, err)
		assert.True(t, eq)
	})

	t.Run("GreaterThan", func(t *testing.T) {
		gt, err := NewFromBigInt(large, EUR).GreaterThan(NewFromBigInt(small, EUR))
		require.NoError(t, err)
		assert.True(t, gt)
	})

	t.Run("LessThan", func(t *testing.T) {
		lt, err := NewFromBigInt(small, EUR).LessThan(NewFromBigInt(large, EUR))
		require.NoError(t, err)
		assert.True(t, lt)
	})

	t.Run("IsZero nil amount", func(t *testing.T) {
		assert.True(t, (&Money{}).IsZero())
	})

	t.Run("IsPositive big value", func(t *testing.T) {
		assert.True(t, NewFromBigInt(small, EUR).IsPositive())
	})

	t.Run("IsNegative big value", func(t *testing.T) {
		assert.True(t, NewFromBigInt(setBigInt("-99999999999999999999"), EUR).IsNegative())
	})
}

func TestMoney_BigInt_Formatting(t *testing.T) {
	t.Run("Display big value", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("1234567890123456789"), USD)
		assert.Equal(t, "$12,345,678,901,234,567.89", m.Display())
	})

	t.Run("DisplayCompact big value", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("100000000000000000000"), USD)
		compact := m.DisplayCompact(1)
		assert.Equal(t, "1000000000B $", compact)
		assert.NotContains(t, compact, "Inf")
	})

	t.Run("DisplayCompact with decimals", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("12345678901234567890"), USD)
		assert.Equal(t, "123456789.01B $", m.DisplayCompact(2))
	})

	t.Run("AsMajorUnits small value", func(t *testing.T) {
		m := New(100, USD)
		assert.InDelta(t, 1.0, m.AsMajorUnits(), 1e-9)
	})

	t.Run("AsMajorUnits nil amount", func(t *testing.T) {
		m := &Money{}
		assert.InDelta(t, 0.0, m.AsMajorUnits(), 1e-9)
	})
}

func TestMoney_BigInt_Operations(t *testing.T) {
	t.Run("Absolute big value", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("-99999999999999999999"), EUR)
		abs := m.Absolute()
		assert.Equal(t, 0, abs.BigAmount().Cmp(setBigInt("99999999999999999999")))
	})

	t.Run("Negative big value", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("99999999999999999999"), EUR)
		neg := m.Negative()
		assert.Equal(t, 0, neg.BigAmount().Cmp(setBigInt("-99999999999999999999")))
	})

	t.Run("Round big value", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("99999999999999999975"), EUR)
		rounded := m.Round()
		assert.Equal(t, 0, rounded.BigAmount().Cmp(setBigInt("100000000000000000000")))
	})
}

func TestMoney_JSON_RoundTrip(t *testing.T) {
	MarshalJSON = defaultMarshalJSON
	UnmarshalJSON = defaultUnmarshalJSON

	tests := []struct {
		name       string
		original   *Money
		expectedBI *big.Int
	}{
		{"small value", New(42, EUR), big.NewInt(42)},
		{"big value", NewFromBigInt(setBigInt("99999999999999999999"), EUR), setBigInt("99999999999999999999")},
		{"negative big value", NewFromBigInt(setBigInt("-99999999999999999999"), EUR), setBigInt("-99999999999999999999")},
		{"zero", New(0, EUR), big.NewInt(0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(tt.original)
			require.NoError(t, err)

			var restored Money
			err = json.Unmarshal(b, &restored)
			require.NoError(t, err)
			assert.Equal(t, 0, restored.BigAmount().Cmp(tt.expectedBI),
				"round trip failed: expected %s, got %s", tt.expectedBI, restored.BigAmount())
		})
	}

	t.Run("marshal big value format", func(t *testing.T) {
		m := NewFromBigInt(setBigInt("99999999999999999999"), USD)
		b, err := json.Marshal(m)
		require.NoError(t, err)
		assert.JSONEq(t, `{"amount":99999999999999999999,"currency":"USD"}`, string(b))
	})

	t.Run("marshal backward compatible", func(t *testing.T) {
		m := New(12345, USD)
		b, err := json.Marshal(m)
		require.NoError(t, err)
		assert.JSONEq(t, `{"amount":12345,"currency":"USD"}`, string(b))
	})

	t.Run("unmarshal big value", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": 99999999999999999999, "currency":"USD"}`), &m)
		require.NoError(t, err)
		assert.Equal(t, 0, m.BigAmount().Cmp(setBigInt("99999999999999999999")))
	})

	t.Run("unmarshal backward compatible", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": 12345, "currency":"USD"}`), &m)
		require.NoError(t, err)
		assert.Equal(t, int64(12345), m.Amount())
		assert.Equal(t, USD, m.Currency().Code)
	})

	t.Run("unmarshal float amount", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": 123.0, "currency":"USD"}`), &m)
		require.NoError(t, err)
		assert.Equal(t, int64(123), m.Amount())
	})

	t.Run("unmarshal fractional amount is rejected", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": 123.7, "currency":"USD"}`), &m)
		require.ErrorIs(t, err, ErrInvalidJSONUnmarshal)
	})

	t.Run("unmarshal whole amount written as float", func(t *testing.T) {
		for _, raw := range []string{"123.0", "1.23e2", "12300e-2"} {
			var m Money
			err := json.Unmarshal([]byte(`{"amount": `+raw+`, "currency":"USD"}`), &m)
			require.NoError(t, err, raw)
			assert.Equal(t, int64(123), m.Amount(), raw)
		}
	})

	t.Run("unmarshal rejects huge exponent", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": 1e999999999, "currency":"USD"}`), &m)
		require.ErrorIs(t, err, ErrInvalidJSONUnmarshal)
	})

	t.Run("unmarshal rejects string amount", func(t *testing.T) {
		var m Money
		err := json.Unmarshal([]byte(`{"amount": "123", "currency":"USD"}`), &m)
		require.ErrorIs(t, err, ErrInvalidJSONUnmarshal)
	})
}

func TestNewFromFloat_DecimalMinorUnits(t *testing.T) {
	cases := []struct {
		name     string
		amount   float64
		currency string
		want     int64
	}{
		{"expense", 19.99, USD, 1999},
		{"twenty-nine cents", 0.29, USD, 29},
		{"fifty-seven cents", 0.57, USD, 57},
		{"one dollar thirteen", 1.13, USD, 113},
		{"negative cents", -0.29, USD, -29},
		{"half rounds up", 0.125, USD, 13},
		{"negative half rounds away from zero", -0.125, USD, -13},
		{"below half rounds down", 0.124, USD, 12},
		{"third decimal rounds up", 19.999, USD, 2000},
		{"zero fraction", 19.99, JPY, 20},
		{"zero fraction below half", 19.49, JPY, 19},
		{"UZS half tiyin", 0.125, UZS, 13},
		{"three fractions", 1.001, KWD, 1001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, NewFromFloat(tc.amount, tc.currency).Amount())
		})
	}
}
