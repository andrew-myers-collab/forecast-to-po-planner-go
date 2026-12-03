package planner

import (
	"math"
	"math/big"
	"sort"
	"strconv"
)

// madScale turns a median absolute deviation into a sigma estimate.
// It is a variable, not a constant, so Go does float64 math at run time
// (Go folds constant expressions with exact arithmetic).
var madScale = 1.4826

// Forecast is the weekly forecast of one item.
type Forecast struct {
	N      int
	Values []float64 // clipped weekly values, oldest first
	Flags  []string
	W      float64 // weekly forecast
	Sigma  float64 // sample standard deviation of Values
	Median *float64
	MAD    *float64
	Limit  *float64 // clip limit, nil when no clip applies
}

// Levels are the stock policy levels of one item.
type Levels struct {
	D   float64 // daily rate
	SS  int     // safety stock
	ROP int     // reorder point
	OUT int     // order-up-to level
}

// Round6 rounds x to 6 decimals with exact decimal rounding (half to even
// on the exact binary value), like Python's round(x, 6).
func Round6(x float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 6, 64), 64)
	return v
}

// Ceil6 removes float noise below 6 decimals, then takes the ceiling.
func Ceil6(x float64) int {
	return int(math.Ceil(Round6(x)))
}

// History returns the weekly quantities from the first recorded week in the
// window to the window end, oldest first. Missing weeks count as 0.
func History(weekly map[Day]int, asOf Day, weeks int) []int {
	end := WindowEnd(asOf)
	start := end - Day(7*weeks)
	first, found := Day(0), false
	for w := range weekly {
		if w >= start && w < end && (!found || w < first) {
			first, found = w, true
		}
	}
	series := []int{}
	if !found {
		return series
	}
	n := int(end-first) / 7
	for k := 0; k < n; k++ {
		series = append(series, weekly[first+Day(7*k)])
	}
	return series
}

// fsum adds floats with Neumaier compensation, the same method as
// Python's built-in sum, so totals match the original to the last bit.
func fsum(xs []float64) float64 {
	total, c := 0.0, 0.0
	for _, x := range xs {
		t := total + x
		if math.Abs(total) >= math.Abs(x) {
			c += (total - t) + x
		} else {
			c += (x - t) + total
		}
		total = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		total += c
	}
	return total
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// stdev is the sample standard deviation. It sums in exact rational
// arithmetic and rounds the square root once, so the result does not
// depend on the order of the values.
func stdev(xs []float64) float64 {
	n := len(xs)
	if n < 2 {
		return 0
	}
	sum := new(big.Rat)
	for _, x := range xs {
		sum.Add(sum, new(big.Rat).SetFloat64(x))
	}
	mean := new(big.Rat).Quo(sum, big.NewRat(int64(n), 1))
	ss := new(big.Rat)
	for _, x := range xs {
		d := new(big.Rat).Sub(new(big.Rat).SetFloat64(x), mean)
		ss.Add(ss, d.Mul(d, d))
	}
	ss.Quo(ss, big.NewRat(int64(n-1), 1))
	f := new(big.Float).SetPrec(256).SetRat(ss)
	v, _ := f.Sqrt(f).Float64()
	return v
}

// NewForecast builds the forecast of a weekly series. ok is false when
// there are fewer than 4 weeks (FPL001).
func NewForecast(series []int) (fc Forecast, ok bool) {
	n := len(series)
	if n < 4 {
		return Forecast{}, false
	}
	vals := make([]float64, n)
	for i, q := range series {
		vals[i] = float64(q)
	}
	fc = Forecast{N: n, Flags: []string{}}
	if n < 8 {
		// FPL002: short history, plain mean.
		fc.Flags = append(fc.Flags, "LOW_CONF")
		fc.W = fsum(vals) / float64(n)
	} else {
		med := median(vals)
		dev := make([]float64, n)
		for i, v := range vals {
			dev[i] = math.Abs(v - med)
		}
		mad := median(dev)
		fc.Median, fc.MAD = &med, &mad
		if mad > 0 {
			// FPL003: cap each week at med + 3 * 1.4826 * mad.
			limit := med + float64(3*madScale*mad)
			fc.Limit = &limit
			clipped := false
			for i, v := range vals {
				if v > limit {
					vals[i] = limit
					clipped = true
				}
			}
			if clipped {
				fc.Flags = append(fc.Flags, "OUTLIER_CLIPPED")
			}
		}
		// Weighted mean, newest week heaviest.
		terms := make([]float64, n)
		for i, v := range vals {
			terms[i] = float64(i+1) * v
		}
		fc.W = fsum(terms) / float64(n*(n+1)/2)
	}
	fc.Values = vals
	fc.Sigma = stdev(vals)
	return fc, true
}

// NewLevels computes daily rate, safety stock, reorder point and
// order-up-to level for lead time and target days.
func NewLevels(w, sigma float64, lead, target int, z float64) Levels {
	d := w / 7
	ss := Ceil6(float64(z*sigma) * math.Sqrt(float64(lead)/7))
	return Levels{
		D:   d,
		SS:  ss,
		ROP: Ceil6(float64(d*float64(lead)) + float64(ss)),
		OUT: Ceil6(float64(d*float64(lead+target)) + float64(ss)),
	}
}

// OrderQty applies the MOQ first, then rounds up to the pack multiple.
func OrderQty(raw, moq, pack int) (q1, q int) {
	q1 = max(raw, moq)
	q = (q1 + pack - 1) / pack * pack
	return q1, q
}
