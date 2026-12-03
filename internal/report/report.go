// Package report writes the plan as text, CSV and JSON, and explains one row.
package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"example.com/forecast-to-po-planner-go/internal/planner"
)

// Column lists of the CSV outputs.
var (
	SuggestionCols = []string{"item", "supplier", "status", "qty", "unit_cost", "value", "flags", "rules", "rationale"}
	DeferredCols   = []string{"item", "supplier", "status", "wanted_qty", "allocated_qty", "shortfall_qty", "shortfall_value", "flags"}
)

// PyFloat prints a float like Python's repr: shortest round-trip digits,
// with ".0" on whole numbers.
func PyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	a := math.Abs(f)
	if a == 0 || (a >= 1e-4 && a < 1e16) {
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	return strconv.FormatFloat(f, 'e', -1, 64)
}

func flagText(flags []string) string {
	if len(flags) == 0 {
		return "-"
	}
	return strings.Join(flags, ",")
}

// Summary builds the text report used by summary.txt and the demo.
func Summary(res planner.Result) string {
	var b strings.Builder
	end := planner.WindowEnd(res.AsOf)
	start := end - planner.Day(7*res.Weeks)
	fmt.Fprintf(&b, "As-of %s  history %s to %s (%d weeks)  z=%s\n", res.AsOf, start, end-1, res.Weeks, PyFloat(res.Z))

	sups := append([]planner.SupplierSummary(nil), res.Suppliers...)
	sort.SliceStable(sups, func(i, j int) bool { return sups[i].Name < sups[j].Name })
	for _, s := range sups {
		capText := "none"
		if s.Cap != nil {
			capText = s.Cap.String()
		}
		fmt.Fprintf(&b, "Supplier %s  cap %s  uncapped %s  allocated %s\n", s.Name, capText, s.Uncapped, s.Allocated)
		for _, r := range res.Rows {
			if r.Supplier == s.Name && r.Qty > 0 {
				fmt.Fprintf(&b, "  %s  qty %d  value %s  %s  %s\n", r.Item, r.Qty, r.Value, r.Status, flagText(r.Flags))
			}
		}
	}

	counts := map[string]int{}
	for _, r := range res.Rows {
		counts[r.Status]++
	}
	statuses := make([]string, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Strings(statuses)
	b.WriteString("Status counts:\n")
	for _, s := range statuses {
		fmt.Fprintf(&b, "  %s: %d\n", s, counts[s])
	}

	var deferred []string
	for _, r := range res.Rows {
		if r.Status == planner.StatusDeferred {
			deferred = append(deferred, r.Item)
		}
	}
	if len(deferred) == 0 {
		deferred = []string{"none"}
	}
	b.WriteString("Deferred items: " + strings.Join(deferred, ", ") + "\n")
	for _, r := range res.Rows {
		if r.Status == planner.StatusError {
			fmt.Fprintf(&b, "ERROR %s: %s\n", r.Item, r.Rationale)
		}
	}
	for _, r := range res.Rows {
		if r.HasFlag(planner.FlagStockoutRisk) {
			fmt.Fprintf(&b, "First stockout risk %s: %s\n", r.Item, r.Rationale)
			break
		}
	}
	return b.String()
}

// csvLine quotes a field only when it holds a comma, quote or line break.
func csvLine(fields ...string) string {
	out := make([]string, len(fields))
	for i, f := range fields {
		if strings.ContainsAny(f, ",\"\r\n") {
			f = `"` + strings.ReplaceAll(f, `"`, `""`) + `"`
		}
		out[i] = f
	}
	return strings.Join(out, ",") + "\n"
}

// SuggestionsCSV is the text of po_suggestions.csv.
func SuggestionsCSV(res planner.Result) string {
	var b strings.Builder
	b.WriteString(csvLine(SuggestionCols...))
	for _, r := range res.Rows {
		cost := ""
		if r.UnitCost != nil {
			cost = r.UnitCost.String()
		}
		b.WriteString(csvLine(r.Item, r.Supplier, r.Status, strconv.Itoa(r.Qty), cost, r.Value.String(),
			strings.Join(r.Flags, ";"), strings.Join(r.Rules, ";"), r.Rationale))
	}
	return b.String()
}

// DeferredCSV is the text of deferred.csv: capped and deferred rows.
func DeferredCSV(res planner.Result) string {
	var b strings.Builder
	b.WriteString(csvLine(DeferredCols...))
	for _, r := range res.Rows {
		if r.Status != planner.StatusCapped && r.Status != planner.StatusDeferred {
			continue
		}
		short := r.WantedQty - r.Qty
		b.WriteString(csvLine(r.Item, r.Supplier, r.Status, strconv.Itoa(r.WantedQty), strconv.Itoa(r.Qty),
			strconv.Itoa(short), r.UnitCost.MulInt(short).String(), strings.Join(r.Flags, ";")))
	}
	return b.String()
}

type supplierJSON struct {
	Cap       *planner.Decimal `json:"cap"`
	Uncapped  planner.Decimal  `json:"uncapped_value"`
	Allocated planner.Decimal  `json:"allocated_value"`
}

// supplierMap writes suppliers as a JSON object in file order.
type supplierMap []planner.SupplierSummary

func (m supplierMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, s := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(s.Name)
		v, err := json.Marshal(supplierJSON{s.Cap, s.Uncapped, s.Allocated})
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type doc struct {
	AsOf      string         `json:"as_of"`
	Weeks     int            `json:"weeks"`
	Z         float64        `json:"z"`
	Suppliers supplierMap    `json:"suppliers"`
	Rows      []*planner.Row `json:"rows"`
}

// JSON is the text of po_suggestions.json.
func JSON(res planner.Result) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(doc{res.AsOf.String(), res.Weeks, res.Z, supplierMap(res.Suppliers), res.Rows})
	return b.Bytes(), err
}

// Write writes the output files to dir. format is csv, json or both.
// deferred.csv and summary.txt are always written.
func Write(res planner.Result, dir, format string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string][]byte{
		"deferred.csv": []byte(DeferredCSV(res)),
		"summary.txt":  []byte(Summary(res)),
	}
	if format == "csv" || format == "both" {
		files["po_suggestions.csv"] = []byte(SuggestionsCSV(res))
	}
	if format == "json" || format == "both" {
		data, err := JSON(res)
		if err != nil {
			return err
		}
		files["po_suggestions.json"] = data
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
