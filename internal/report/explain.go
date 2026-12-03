package report

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"example.com/forecast-to-po-planner-go/internal/planner"
)

// SavedRow is one row as read back from po_suggestions.json.
type SavedRow struct {
	Item      string       `json:"item"`
	Supplier  string       `json:"supplier"`
	Status    string       `json:"status"`
	Qty       int          `json:"qty"`
	Value     string       `json:"value"`
	Flags     []string     `json:"flags"`
	Rules     []string     `json:"rules"`
	Rationale string       `json:"rationale"`
	Calc      planner.Calc `json:"calc"`
}

// LoadRow finds one item in dir/po_suggestions.json.
func LoadRow(dir, item string) (SavedRow, error) {
	path := filepath.Join(dir, "po_suggestions.json")
	data, err := os.ReadFile(path)
	var saved struct {
		Rows []SavedRow `json:"rows"`
	}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil {
		return SavedRow{}, &planner.InputError{Msg: fmt.Sprintf("cannot read %s; run plan with --format json or both", path)}
	}
	for _, r := range saved.Rows {
		if r.Item == item {
			return r, nil
		}
	}
	return SavedRow{}, &planner.InputError{Msg: fmt.Sprintf("item %s not in %s", item, path)}
}

func intList(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.Itoa(x)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func round3List(xs []float64) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 3, 64), 64)
		parts[i] = PyFloat(v)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func nullText(n planner.NullFloat) string {
	if !n.Valid {
		return "None"
	}
	if n.V == math.Trunc(n.V) && math.Abs(n.V) < 1e15 {
		return strconv.FormatFloat(n.V, 'f', -1, 64)
	}
	return PyFloat(n.V)
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func derefF(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// Explain prints each step of the calculation of one row.
func Explain(r SavedRow) string {
	c := r.Calc
	out := []string{fmt.Sprintf("Item %s  supplier %s  status %s", r.Item, r.Supplier, r.Status)}
	if c.Problems != nil {
		return strings.Join(append(out, "Bad data: "+strings.Join(c.Problems, "; ")), "\n")
	}
	out = append(out,
		fmt.Sprintf("1. History window ends before %s (%d weeks max).", c.WindowEnd, deref(c.Weeks)),
		fmt.Sprintf("2. Weekly series (oldest first), n=%d: %s", len(c.Series), intList(c.Series)))
	if c.N == nil {
		out = append(out, fmt.Sprintf("3. n < 4: no history. Stock position IP=%d.", deref(c.IP)), r.Rationale)
		return strings.Join(out, "\n")
	}
	out = append(out,
		fmt.Sprintf("3. Outlier clip: median=%s mad=%s limit=%s; clipped series: %s",
			nullText(c.Median), nullText(c.MAD), nullText(c.ClipLimit), round3List(c.Clipped)),
		fmt.Sprintf("4. Forecast W=%.4f/week; sigma=%.4f", derefF(c.W), derefF(c.Sigma)))
	if c.D == nil {
		out = append(out, "5. W is 0: no demand.", r.Rationale)
		return strings.Join(out, "\n")
	}
	out = append(out,
		fmt.Sprintf("5. Daily rate d=%.4f; z=%s; lead time L=%d; SS=%d", *c.D, PyFloat(derefF(c.Z)), deref(c.LeadTimeDays), deref(c.SS)),
		fmt.Sprintf("6. IP=%d  ROP=%d  OUT=%d", deref(c.IP), deref(c.ROP), deref(c.OUT)))
	if c.Raw == nil {
		out = append(out, "7. IP > ROP: no order needed.")
		return strings.Join(out, "\n")
	}
	pack := deref(c.PackMultiple)
	out = append(out,
		fmt.Sprintf("7. raw=OUT-IP=%d; q1=max(raw, MOQ %d)=%d; q=ceil(q1/%d)*%d=%d", *c.Raw, deref(c.MOQ), deref(c.Q1), pack, pack, deref(c.Q)),
		fmt.Sprintf("8. Cover before delivery: %.2f days", derefF(c.CoverDays)))
	if s := c.CapStep; s != nil {
		out = append(out, fmt.Sprintf("9. Cap step: {'cap_remaining_before': '%s', 'value': '%s', 'result': '%s'}",
			s.CapRemainingBefore, s.Value, s.Result))
	}
	flags := "none"
	if len(r.Flags) > 0 {
		flags = strings.Join(r.Flags, ", ")
	}
	out = append(out,
		fmt.Sprintf("Flags: %s  Rules: %s", flags, strings.Join(r.Rules, ", ")),
		fmt.Sprintf("Final: status %s  qty %d  value %s", r.Status, r.Qty, r.Value))
	return strings.Join(out, "\n")
}
