// Package money implements integer minor-unit money.
//
// Kura never uses floating point for amounts. Every amount is an int64 count of
// a currency's minor unit: cents for EUR/USD (exponent 2), whole yen for JPY
// (exponent 0), millimes for TND (exponent 3).
package money

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Currency is an ISO-4217 currency code together with its minor-unit exponent.
type Currency struct {
	Code     string
	Exponent int
	Symbol   string
}

var (
	// ErrUnknownCurrency is returned when a code is not in the registry.
	ErrUnknownCurrency = errors.New("money: unknown currency")
	// ErrOverflow is returned when an int64 amount would overflow.
	ErrOverflow = errors.New("money: int64 overflow")
	// ErrDivideByZero is returned when a conversion rate has a zero denominator.
	ErrDivideByZero = errors.New("money: zero denominator")
	// ErrUnrepresentable is returned when an exact result does not fit in int64.
	ErrUnrepresentable = errors.New("money: result does not fit in int64")
)

// registry holds the currencies Kura understands, keyed by ISO-4217 code.
var registry = map[string]Currency{
	"AUD": {Code: "AUD", Exponent: 2, Symbol: "A$"},
	"BHD": {Code: "BHD", Exponent: 3, Symbol: "BD"},
	"CAD": {Code: "CAD", Exponent: 2, Symbol: "C$"},
	"CHF": {Code: "CHF", Exponent: 2, Symbol: "CHF"},
	"CNY": {Code: "CNY", Exponent: 2, Symbol: "CNY"},
	"EUR": {Code: "EUR", Exponent: 2, Symbol: "€"},
	"GBP": {Code: "GBP", Exponent: 2, Symbol: "£"},
	"JPY": {Code: "JPY", Exponent: 0, Symbol: "¥"},
	"KRW": {Code: "KRW", Exponent: 0, Symbol: "₩"},
	"KWD": {Code: "KWD", Exponent: 3, Symbol: "KD"},
	"SGD": {Code: "SGD", Exponent: 2, Symbol: "S$"},
	"TND": {Code: "TND", Exponent: 3, Symbol: "د.ت"},
	"USD": {Code: "USD", Exponent: 2, Symbol: "$"},
}

// Lookup resolves an ISO-4217 code (case-insensitive) to its Currency.
func Lookup(code string) (Currency, error) {
	c, ok := registry[strings.ToUpper(strings.TrimSpace(code))]
	if !ok {
		return Currency{}, fmt.Errorf("%w: %q", ErrUnknownCurrency, code)
	}
	return c, nil
}

// MustLookup is Lookup for package-level data that is known to be valid.
func MustLookup(code string) Currency {
	c, err := Lookup(code)
	if err != nil {
		panic(err)
	}
	return c
}

// Scale returns the number of minor units in one major unit (10^Exponent).
func (c Currency) Scale() int64 {
	s := int64(1)
	for i := 0; i < c.Exponent; i++ {
		s *= 10
	}
	return s
}

// Format renders amount (minor units) as a plain decimal string without locale
// grouping, honouring the currency exponent.
func (c Currency) Format(amount int64) string {
	s := strconv.FormatInt(amount, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	if c.Exponent > 0 {
		if len(s) <= c.Exponent {
			s = strings.Repeat("0", c.Exponent+1-len(s)) + s
		}
		cut := len(s) - c.Exponent
		s = s[:cut] + "." + s[cut:]
	}
	if neg {
		return "-" + s
	}
	return s
}

// Add returns a+b, or ErrOverflow if the sum does not fit in int64.
func Add(a, b int64) (int64, error) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, ErrOverflow
	}
	return s, nil
}

// Sub returns a-b, or ErrOverflow if the difference does not fit in int64.
func Sub(a, b int64) (int64, error) {
	nb, err := Neg(b)
	if err != nil {
		return 0, err
	}
	return Add(a, nb)
}

// Neg returns -a, or ErrOverflow for math.MinInt64.
func Neg(a int64) (int64, error) {
	if a == math.MinInt64 {
		return 0, ErrOverflow
	}
	return -a, nil
}

// Sign returns -1, 0 or +1 for the sign of amount.
func Sign(amount int64) int {
	switch {
	case amount < 0:
		return -1
	case amount > 0:
		return 1
	default:
		return 0
	}
}

// Rounding selects how an inexact conversion is rounded to a minor unit.
type Rounding int

const (
	// RoundHalfEven rounds ties to the nearest even minor unit (banker's rounding).
	RoundHalfEven Rounding = iota
	// RoundHalfUp rounds ties away from zero.
	RoundHalfUp
	// RoundDown truncates toward zero.
	RoundDown
	// RoundUp rounds away from zero.
	RoundUp
)

// Convert multiplies amount by the exact rational rate num/den and rounds the
// result to a minor unit with mode. The arithmetic is exact (big.Int), so the
// only loss is the documented rounding step.
func Convert(amount, num, den int64, mode Rounding) (int64, error) {
	if den == 0 {
		return 0, ErrDivideByZero
	}
	p := new(big.Int).Mul(big.NewInt(amount), big.NewInt(num))
	d := big.NewInt(den)
	q, r := new(big.Int).QuoRem(p, d, new(big.Int))
	if r.Sign() == 0 {
		return toInt64(q)
	}

	// QuoRem truncates toward zero, so |q| underestimates and r carries the
	// sign of p. Compare 2|r| against |den| to decide the magnitude.
	twice := new(big.Int).Lsh(new(big.Int).Abs(r), 1)
	cmp := twice.Cmp(new(big.Int).Abs(d))

	away := false
	switch mode {
	case RoundDown:
		away = false
	case RoundUp:
		away = true
	case RoundHalfUp:
		away = cmp >= 0
	case RoundHalfEven:
		switch {
		case cmp > 0:
			away = true
		case cmp == 0:
			away = q.Bit(0) == 1 // tie: round to even
		}
	default:
		return 0, fmt.Errorf("money: unknown rounding mode %d", mode)
	}

	if away {
		if p.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return toInt64(q)
}

func toInt64(v *big.Int) (int64, error) {
	if !v.IsInt64() {
		return 0, ErrUnrepresentable
	}
	return v.Int64(), nil
}
