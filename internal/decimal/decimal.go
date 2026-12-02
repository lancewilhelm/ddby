package decimal

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
)

// Decimal represents an exact base-10 value equal to coeff * 10^exp.
type Decimal struct {
	coeff *big.Int
	exp   int
}

var (
	// ErrInvalid is returned when a string cannot be parsed as a finite decimal number.
	ErrInvalid = errors.New("invalid decimal")
	bigTen     = big.NewInt(10)
)

// Zero returns the exact decimal value 0.
func Zero() Decimal {
	return Decimal{coeff: new(big.Int), exp: 0}
}

// Parse parses a finite base-10 decimal string (optional sign, decimal point,
// and optional scientific notation exponent).
func Parse(raw string) (Decimal, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Decimal{}, ErrInvalid
	}

	neg := false
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		neg = true
		s = s[1:]
	}
	if s == "" {
		return Decimal{}, ErrInvalid
	}

	exp := 0
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		expPart := s[idx+1:]
		if expPart == "" {
			return Decimal{}, ErrInvalid
		}
		parsedExp, err := strconv.Atoi(expPart)
		if err != nil {
			return Decimal{}, ErrInvalid
		}
		exp = parsedExp
		s = s[:idx]
		if s == "" {
			return Decimal{}, ErrInvalid
		}
	}

	dotIdx := strings.IndexByte(s, '.')
	var digits string
	if dotIdx >= 0 {
		if strings.IndexByte(s[dotIdx+1:], '.') >= 0 {
			return Decimal{}, ErrInvalid
		}
		intPart := s[:dotIdx]
		fracPart := s[dotIdx+1:]
		if intPart == "" && fracPart == "" {
			return Decimal{}, ErrInvalid
		}
		digits = intPart + fracPart
		exp -= len(fracPart)
	} else {
		digits = s
	}

	if digits == "" {
		return Decimal{}, ErrInvalid
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return Decimal{}, ErrInvalid
		}
	}

	coeff, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return Decimal{}, ErrInvalid
	}
	if neg && coeff.Sign() != 0 {
		coeff.Neg(coeff)
	}
	if coeff.Sign() == 0 {
		return Zero(), nil
	}
	return Decimal{coeff: coeff, exp: exp}, nil
}

// Add returns d + other with exact base-10 precision.
func (d Decimal) Add(other Decimal) Decimal {
	a := d.coeff
	if a == nil {
		a = new(big.Int)
	}
	b := other.coeff
	if b == nil {
		b = new(big.Int)
	}
	if a.Sign() == 0 {
		return Decimal{coeff: new(big.Int).Set(b), exp: other.exp}
	}
	if b.Sign() == 0 {
		return Decimal{coeff: new(big.Int).Set(a), exp: d.exp}
	}

	exp := d.exp
	ac := new(big.Int).Set(a)
	bc := new(big.Int).Set(b)
	if d.exp > other.exp {
		ac.Mul(ac, pow10(d.exp-other.exp))
		exp = other.exp
	} else if other.exp > d.exp {
		bc.Mul(bc, pow10(other.exp-d.exp))
	}
	sum := ac.Add(ac, bc)
	if sum.Sign() == 0 {
		return Zero()
	}
	return Decimal{coeff: sum, exp: exp}
}

// Neg returns -d. Zero remains positive zero.
func (d Decimal) Neg() Decimal {
	if d.coeff == nil || d.coeff.Sign() == 0 {
		return Zero()
	}
	return Decimal{coeff: new(big.Int).Neg(d.coeff), exp: d.exp}
}

// IsZero reports whether d == 0.
func (d Decimal) IsZero() bool {
	return d.coeff == nil || d.coeff.Sign() == 0
}

// IsNegative reports whether d < 0.
func (d Decimal) IsNegative() bool {
	return d.coeff != nil && d.coeff.Sign() < 0
}

// String formats d in plain fixed-point notation with trailing fractional zeros
// removed, matching decimal.js's toFixed() output.
func (d Decimal) String() string {
	if d.IsZero() {
		return "0"
	}

	neg := d.coeff.Sign() < 0
	abs := new(big.Int).Abs(d.coeff)
	digits := abs.String()

	var out string
	switch {
	case d.exp >= 0:
		out = digits + strings.Repeat("0", d.exp)
	default:
		scale := -d.exp
		var intPart, fracPart string
		if len(digits) <= scale {
			intPart = "0"
			fracPart = strings.Repeat("0", scale-len(digits)) + digits
		} else {
			split := len(digits) - scale
			intPart = digits[:split]
			fracPart = digits[split:]
		}
		fracPart = strings.TrimRight(fracPart, "0")
		if fracPart == "" {
			out = intPart
		} else {
			out = intPart + "." + fracPart
		}
	}

	if neg {
		return "-" + out
	}
	return out
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil)
}
