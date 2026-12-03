package planner

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Column lists of the three input files.
var (
	SalesCols    = []string{"item", "week_start", "qty"}
	ItemCols     = []string{"item", "supplier", "on_hand", "on_order", "lead_time_days", "target_days", "moq", "pack_multiple", "unit_cost"}
	SupplierCols = []string{"supplier", "weekly_cap_value"}
)

// InputError is a bad input file or option. The CLI maps it to exit code 2.
type InputError struct{ Msg string }

func (e *InputError) Error() string { return e.Msg }

func inputErr(format string, a ...any) error {
	return &InputError{fmt.Sprintf(format, a...)}
}

// Sales maps item -> week start -> quantity.
type Sales map[string]map[Day]int

// ItemRow is one row of items.csv, still as text. Numbers are parsed per
// item so that one bad row becomes an ERROR row and the others still run.
type ItemRow struct {
	Item, Supplier, OnHand, OnOrder, LeadTimeDays, TargetDays, MOQ, PackMultiple, UnitCost string
}

// Supplier is one row of suppliers.csv. A nil Cap means no cap.
type Supplier struct {
	Name string
	Cap  *Decimal
}

// readCSV returns the data rows as maps keyed by header name.
func readCSV(path string, cols []string) ([]map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &InputError{err.Error()}
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	recs, err := r.ReadAll()
	if err != nil {
		return nil, inputErr("%s: %v", path, err)
	}
	var header []string
	if len(recs) > 0 {
		header = recs[0]
	}
	var missing []string
	for _, c := range cols {
		found := false
		for _, h := range header {
			if h == c {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return nil, inputErr("%s: missing column(s): %s", path, strings.Join(missing, ", "))
	}
	rows := make([]map[string]string, 0, len(recs))
	for _, rec := range recs[1:] {
		m := map[string]string{}
		for i, h := range header {
			if i < len(rec) {
				m[h] = rec[i]
			}
		}
		rows = append(rows, m)
	}
	return rows, nil
}

// LoadSales reads sales.csv. Weeks must be Mondays and qty >= 0.
func LoadSales(path string) (Sales, error) {
	rows, err := readCSV(path, SalesCols)
	if err != nil {
		return nil, err
	}
	sales := Sales{}
	for i, r := range rows {
		line := i + 2
		week, err1 := ParseDay(strings.TrimSpace(r["week_start"]))
		qty, err2 := strconv.Atoi(strings.TrimSpace(r["qty"]))
		if err1 != nil || err2 != nil {
			return nil, inputErr("%s line %d: bad week_start or qty", path, line)
		}
		if week.Weekday() != 0 || qty < 0 {
			return nil, inputErr("%s line %d: week_start must be a Monday and qty >= 0", path, line)
		}
		item := strings.TrimSpace(r["item"])
		weeks := sales[item]
		if weeks == nil {
			weeks = map[Day]int{}
			sales[item] = weeks
		}
		if _, dup := weeks[week]; dup {
			return nil, inputErr("%s line %d: duplicate item and week", path, line)
		}
		weeks[week] = qty
	}
	return sales, nil
}

// LoadItems reads items.csv. Item ids must be unique.
func LoadItems(path string) ([]ItemRow, error) {
	rows, err := readCSV(path, ItemCols)
	if err != nil {
		return nil, err
	}
	var items []ItemRow
	seen := map[string]bool{}
	for _, r := range rows {
		f := func(k string) string { return strings.TrimSpace(r[k]) }
		it := ItemRow{f("item"), f("supplier"), f("on_hand"), f("on_order"), f("lead_time_days"),
			f("target_days"), f("moq"), f("pack_multiple"), f("unit_cost")}
		if seen[it.Item] {
			return nil, inputErr("%s: duplicate item %s", path, it.Item)
		}
		seen[it.Item] = true
		items = append(items, it)
	}
	return items, nil
}

// LoadSuppliers reads suppliers.csv. An empty cap means no cap.
func LoadSuppliers(path string) ([]Supplier, error) {
	rows, err := readCSV(path, SupplierCols)
	if err != nil {
		return nil, err
	}
	var sups []Supplier
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r["supplier"])
		text := strings.TrimSpace(r["weekly_cap_value"])
		var capValue *Decimal
		if text != "" {
			d, err := ParseDecimal(text)
			if err != nil {
				return nil, inputErr("%s: bad cap for %s", path, name)
			}
			capValue = &d
		}
		if seen[name] || (capValue != nil && capValue.Sign() < 0) {
			return nil, inputErr("%s: duplicate supplier or negative cap for %s", path, name)
		}
		seen[name] = true
		sups = append(sups, Supplier{name, capValue})
	}
	return sups, nil
}
