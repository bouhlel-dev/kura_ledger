package money_test

import (
	"errors"
	"math"
	"testing"

	"github.com/kura-project/kura/api/internal/money"
)

func TestLookupExponents(t *testing.T) {
	cases := map[string]int{"JPY": 0, "KRW": 0, "USD": 2, "EUR": 2, "GBP": 2, "TND": 3, "KWD": 3, "BHD": 3}
	for code, exp := range cases {
		c, err := money.Lookup(code)
		if err != nil {
			t.Fatalf("Lookup(%q): %v", code, err)
		}
		if c.Exponent != exp {
			t.Errorf("%s exponent = %d, want %d", code, c.Exponent, exp)
		}
	}
	if _, err := money.Lookup("XYZ"); !errors.Is(err, money.ErrUnknownCurrency) {
		t.Fatalf("Lookup(XYZ) err = %v, want ErrUnknownCurrency", err)
	}
	if c, err := money.Lookup("jpy"); err != nil || c.Code != "JPY" {
		t.Fatalf("Lookup must be case-insensitive, got %v %v", c, err)
	}
}

func TestFormatHonoursExponent(t *testing.T) {
	cases := []struct {
		code   string
		amount int64
		want   string
	}{
		{"JPY", 1234, "1234"},
		{"JPY", -7, "-7"},
		{"USD", 123456, "1234.56"},
		{"USD", -5, "-0.05"},
		{"USD", 0, "0.00"},
		{"USD", 100, "1.00"},
		{"EUR", 1, "0.01"},
		{"TND", 1234567, "1234.567"},
		{"TND", 7, "0.007"},
		{"KWD", math.MinInt64, "-9223372036854775.808"},
	}
	for _, tc := range cases {
		c := money.MustLookup(tc.code)
		if got := c.Format(tc.amount); got != tc.want {
			t.Errorf("%s.Format(%d) = %q, want %q", tc.code, tc.amount, got, tc.want)
		}
	}
}

func TestScale(t *testing.T) {
	for code, want := range map[string]int64{"JPY": 1, "USD": 100, "TND": 1000} {
		if got := money.MustLookup(code).Scale(); got != want {
			t.Errorf("%s.Scale() = %d, want %d", code, got, want)
		}
	}
}

func TestAddSubOverflow(t *testing.T) {
	if _, err := money.Add(math.MaxInt64, 1); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Add overflow err = %v, want ErrOverflow", err)
	}
	if _, err := money.Add(math.MinInt64, -1); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Add underflow err = %v, want ErrOverflow", err)
	}
	if _, err := money.Neg(math.MinInt64); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Neg(MinInt64) err = %v, want ErrOverflow", err)
	}
	if _, err := money.Sub(0, math.MinInt64); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Sub underflow err = %v, want ErrOverflow", err)
	}
	if got, err := money.Sub(5, 8); err != nil || got != -3 {
		t.Errorf("Sub(5,8) = %d, %v; want -3, nil", got, err)
	}
}

func TestConvertRounding(t *testing.T) {
	// 1234 minor units at 1/3 -> 411.333...
	cases := []struct {
		amount int64
		mode   money.Rounding
		want   int64
	}{
		{1234, money.RoundDown, 411},
		{1234, money.RoundUp, 412},
		{1234, money.RoundHalfUp, 411},
		{1234, money.RoundHalfEven, 411},
	}
	for _, tc := range cases {
		got, err := money.Convert(tc.amount, 1, 3, tc.mode)
		if err != nil {
			t.Fatalf("Convert(%d,1,3): %v", tc.amount, err)
		}
		if got != tc.want {
			t.Errorf("Convert(%d,1,3,%d) = %d, want %d", tc.amount, tc.mode, got, tc.want)
		}
	}

	// Exact half: 5 / 2 = 2.5 -> half-even keeps 2, half-up gives 3.
	if got, _ := money.Convert(5, 1, 2, money.RoundHalfEven); got != 2 {
		t.Errorf("half-even of 2.5 = %d, want 2", got)
	}
	if got, _ := money.Convert(5, 1, 2, money.RoundHalfUp); got != 3 {
		t.Errorf("half-up of 2.5 = %d, want 3", got)
	}
	if got, _ := money.Convert(7, 1, 2, money.RoundHalfEven); got != 4 {
		t.Errorf("half-even of 3.5 = %d, want 4", got)
	}

	// Negative amounts round symmetrically (away from zero means more negative).
	if got, _ := money.Convert(-5, 1, 2, money.RoundHalfUp); got != -3 {
		t.Errorf("half-up of -2.5 = %d, want -3", got)
	}
	if got, _ := money.Convert(-5, 1, 2, money.RoundDown); got != -2 {
		t.Errorf("round-down of -2.5 = %d, want -2", got)
	}

	// JPY has no minor unit: 100 JPY at 1/3 rounds to 33.
	if got, _ := money.Convert(100, 1, 3, money.RoundHalfEven); got != 33 {
		t.Errorf("Convert(100,1,3) = %d, want 33", got)
	}
}

func TestConvertGuards(t *testing.T) {
	if _, err := money.Convert(10, 1, 0, money.RoundHalfEven); !errors.Is(err, money.ErrDivideByZero) {
		t.Errorf("zero denominator err = %v, want ErrDivideByZero", err)
	}
	if _, err := money.Convert(math.MaxInt64, math.MaxInt64, 1, money.RoundDown); !errors.Is(err, money.ErrUnrepresentable) {
		t.Errorf("overflowing conversion err = %v, want ErrUnrepresentable", err)
	}
	// A big but representable product must not be truncated to float precision.
	got, err := money.Convert(1_000_000_000_000, 3, 1, money.RoundHalfEven)
	if err != nil || got != 3_000_000_000_000 {
		t.Errorf("Convert(1e12,3,1) = %d, %v; want 3000000000000", got, err)
	}
}
