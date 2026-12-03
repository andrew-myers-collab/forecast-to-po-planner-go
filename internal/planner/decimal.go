package planner

import (
	"errors"
	"strconv"
	"strings"
)

// Decimal is an exact base-10 number: Coef * 10^-Scale.
// It keeps the scale of its inputs, so "2.50" * 4 prints as "10.00"
// and "14" * 3 prints as "42". Money never goes through float64.
type Decimal struct {
	Coef  int64
	Scale int
}

var errDecimal = errors.New("not a plain decimal number")

// ParseDecimal reads a plain decimal such as "12", "-3.5", "+0.10" or ".5".
// Exponent forms, NaN and Infinity are rejected.
func ParseDecimal(s string) (Decimal, error) {
	t := s
	neg := false
	if t != "" && (t[0] == '+' || t[0] == '-') {
		neg = t[0] == '-'
		t = t[1:]
	}
	whole, frac, _ := strings.Cut(t, ".")
	digits := whole + frac
	if digits == "" || len(digits) > 18 {
		return Decimal{}, errDecimal
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return Decimal{}, errDecimal
		}
	}
	c, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return Decimal{}, errDecimal
	}
	if neg {
		c = -c
	}
	return Decimal{Coef: c, Scale: len(frac)}, nil
}

// MustDecimal is ParseDecimal for constants in code and tests.
func MustDecimal(s string) Decimal {
	d, err := ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return d
}

func pow10(n int) int64 {
	p := int64(1)
	for i := 0; i < n; i++ {
		p *= 10
	}
	return p
}

// align returns both coefficients at the larger scale.
func align(a, b Decimal) (int64, int64, int) {
	switch {
	case a.Scale > b.Scale:
		return a.Coef, b.Coef * pow10(a.Scale-b.Scale), a.Scale
	case b.Scale > a.Scale:
		return a.Coef * pow10(b.Scale-a.Scale), b.Coef, b.Scale
	}
	return a.Coef, b.Coef, a.Scale
}

// Add returns a + b at the larger scale.
func (a Decimal) Add(b Decimal) Decimal {
	x, y, s := align(a, b)
	return Decimal{x + y, s}
}

// Sub returns a - b at the larger scale.
func (a Decimal) Sub(b Decimal) Decimal {
	x, y, s := align(a, b)
	return Decimal{x - y, s}
}

// MulInt returns a * n with the scale of a.
func (a Decimal) MulInt(n int) Decimal {
	return Decimal{a.Coef * int64(n), a.Scale}
}

// Cmp returns -1, 0 or +1.
func (a Decimal) Cmp(b Decimal) int {
	x, y, _ := align(a, b)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// Sign returns -1, 0 or +1.
func (a Decimal) Sign() int {
	return a.Cmp(Decimal{})
}

// Quo returns a / b truncated toward zero, as an integer. b must not be 0.
func (a Decimal) Quo(b Decimal) int64 {
	x, y, _ := align(a, b)
	return x / y
}

// String prints the number the way Python's decimal module does for
// numbers without a positive exponent.
func (a Decimal) String() string {
	c := a.Coef
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	ds := strconv.FormatInt(c, 10)
	adjusted := len(ds) - 1 - a.Scale
	switch {
	case a.Scale == 0:
		return sign + ds
	case adjusted < -6:
		out := ds[:1]
		if len(ds) > 1 {
			out += "." + ds[1:]
		}
		return sign + out + "E" + strconv.Itoa(adjusted)
	}
	if len(ds) <= a.Scale {
		ds = strings.Repeat("0", a.Scale-len(ds)+1) + ds
	}
	cut := len(ds) - a.Scale
	return sign + ds[:cut] + "." + ds[cut:]
}

// MarshalJSON writes the number as a JSON string, like the original.
func (a Decimal) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(a.String())), nil
}
