package planner

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Status values of a plan row.
const (
	StatusOrder        = "ORDER"
	StatusSkipped      = "SKIPPED_NO_HISTORY"
	StatusNoOrder      = "NO_ORDER_NEEDED"
	StatusCapped       = "CAPPED"
	StatusDeferred     = "DEFERRED_CAP"
	StatusError        = "ERROR"
	StatusNoDemand     = "NO_DEMAND"
	FlagStockoutRisk   = "STOCKOUT_RISK"
	FlagNoCap          = "NO_CAP"
	FlagMOQDriven      = "MOQ_DRIVEN"
	FlagPackRounded    = "PACK_ROUNDED"
	FlagOutlierClipped = "OUTLIER_CLIPPED"
	FlagLowConf        = "LOW_CONF"
)

// FlagRule and StatusRule map flags and statuses to rule IDs.
var (
	FlagRule = map[string]string{FlagLowConf: "FPL002", FlagOutlierClipped: "FPL003", FlagMOQDriven: "FPL005",
		FlagPackRounded: "FPL006", FlagStockoutRisk: "FPL009", FlagNoCap: "FPL012"}
	StatusRule = map[string]string{StatusSkipped: "FPL001", StatusNoOrder: "FPL004", StatusCapped: "FPL007",
		StatusDeferred: "FPL008", StatusError: "FPL010", StatusNoDemand: "FPL011"}
)

// NullFloat is a float that can be absent (omitted from JSON) or null.
type NullFloat struct {
	Set   bool // key present in JSON
	Valid bool // value is not null
	V     float64
}

func someFloat(p *float64) NullFloat {
	if p == nil {
		return NullFloat{Set: true}
	}
	return NullFloat{Set: true, Valid: true, V: *p}
}

// IsZero tells encoding/json (omitzero) to leave the key out.
func (n NullFloat) IsZero() bool { return !n.Set }

func (n NullFloat) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return []byte(strconv.FormatFloat(n.V, 'g', -1, 64)), nil
}

func (n *NullFloat) UnmarshalJSON(b []byte) error {
	n.Set = true
	if string(b) == "null" {
		return nil
	}
	v, err := strconv.ParseFloat(string(b), 64)
	n.Valid, n.V = err == nil, v
	return err
}

// CapStep records what the supplier cap did to one order row.
type CapStep struct {
	CapRemainingBefore string `json:"cap_remaining_before"`
	Value              string `json:"value"`
	Result             string `json:"result"`
}

// Calc holds the intermediate numbers of one row. Keys appear in JSON only
// for the steps the row reached, as in the original.
type Calc struct {
	Problems     []string  `json:"problems,omitzero"`
	AsOf         string    `json:"as_of,omitzero"`
	WindowEnd    string    `json:"window_end,omitzero"`
	Weeks        *int      `json:"weeks,omitzero"`
	Z            *float64  `json:"z,omitzero"`
	Series       []int     `json:"series,omitzero"`
	IP           *int      `json:"IP,omitzero"`
	LeadTimeDays *int      `json:"lead_time_days,omitzero"`
	TargetDays   *int      `json:"target_days,omitzero"`
	MOQ          *int      `json:"moq,omitzero"`
	PackMultiple *int      `json:"pack_multiple,omitzero"`
	N            *int      `json:"n,omitzero"`
	Clipped      []float64 `json:"clipped,omitzero"`
	Median       NullFloat `json:"median,omitzero"`
	MAD          NullFloat `json:"mad,omitzero"`
	ClipLimit    NullFloat `json:"clip_limit,omitzero"`
	W            *float64  `json:"W,omitzero"`
	Sigma        *float64  `json:"sigma,omitzero"`
	D            *float64  `json:"d,omitzero"`
	SS           *int      `json:"SS,omitzero"`
	ROP          *int      `json:"ROP,omitzero"`
	OUT          *int      `json:"OUT,omitzero"`
	Raw          *int      `json:"raw,omitzero"`
	Q1           *int      `json:"q1,omitzero"`
	Q            *int      `json:"q,omitzero"`
	CoverDays    *float64  `json:"cover_days,omitzero"`
	CapStep      *CapStep  `json:"cap_step,omitzero"`
}

// Row is one item in the plan.
type Row struct {
	Item      string   `json:"item"`
	Supplier  string   `json:"supplier"`
	Status    string   `json:"status"`
	Qty       int      `json:"qty"`
	WantedQty int      `json:"wanted_qty"`
	UnitCost  *Decimal `json:"unit_cost"`
	Value     Decimal  `json:"value"`
	Flags     []string `json:"flags"`
	Rules     []string `json:"rules"`
	Rationale string   `json:"rationale"`
	Calc      Calc     `json:"calc"`
	Cover     *float64 `json:"cover"`
}

// HasFlag reports whether the row carries flag f.
func (r *Row) HasFlag(f string) bool {
	for _, x := range r.Flags {
		if x == f {
			return true
		}
	}
	return false
}

// SupplierSummary is the cap result of one supplier.
type SupplierSummary struct {
	Name      string
	Cap       *Decimal
	Uncapped  Decimal
	Allocated Decimal
}

// Result is a full plan. Rows are sorted by supplier, then item.
type Result struct {
	AsOf      Day
	Weeks     int
	Z         float64
	Rows      []*Row
	Suppliers []SupplierSummary // in file order
}

func ptr[T any](v T) *T { return &v }

type item struct {
	onHand, onOrder, lead, target, moq, pack int
	cost                                     Decimal
}

// parseItem returns the parsed numbers or the list of FPL010 problems.
func parseItem(r ItemRow, known map[string]bool) (item, []string) {
	var it item
	texts := []string{r.OnHand, r.OnOrder, r.LeadTimeDays, r.TargetDays, r.MOQ, r.PackMultiple}
	dst := []*int{&it.onHand, &it.onOrder, &it.lead, &it.target, &it.moq, &it.pack}
	for i, t := range texts {
		v, err := strconv.Atoi(t)
		if err != nil {
			return it, []string{"unreadable number"}
		}
		*dst[i] = v
	}
	cost, err := ParseDecimal(r.UnitCost)
	if err != nil {
		return it, []string{"unreadable number"}
	}
	it.cost = cost
	var problems []string
	if it.pack <= 0 {
		problems = append(problems, "pack_multiple <= 0")
	}
	if it.moq < 0 {
		problems = append(problems, "moq < 0")
	}
	for _, f := range []struct {
		name string
		v    int
	}{{"on_hand", it.onHand}, {"on_order", it.onOrder}, {"lead_time_days", it.lead}, {"target_days", it.target}} {
		if f.v < 0 {
			problems = append(problems, f.name+" < 0")
		}
	}
	if it.cost.Sign() < 0 {
		problems = append(problems, "unit_cost < 0")
	}
	if !known[r.Supplier] {
		problems = append(problems, "unknown supplier")
	}
	return it, problems
}

func newRow(r ItemRow, status, rationale string, calc Calc, cost *Decimal, flags []string) *Row {
	return &Row{Item: r.Item, Supplier: r.Supplier, Status: status, UnitCost: cost,
		Flags: append([]string{}, flags...), Rules: []string{}, Rationale: rationale, Calc: calc}
}

// PlanItem plans one item without the supplier cap.
func PlanItem(r ItemRow, weekly map[Day]int, known map[string]bool, asOf Day, weeks int, z float64) *Row {
	it, problems := parseItem(r, known)
	if len(problems) > 0 {
		text := "Bad data: " + strings.Join(problems, "; ") + "."
		return newRow(r, StatusError, text, Calc{Problems: problems}, nil, nil)
	}
	series := History(weekly, asOf, weeks)
	ip := it.onHand + it.onOrder
	cost := it.cost
	calc := Calc{AsOf: asOf.String(), WindowEnd: WindowEnd(asOf).String(), Weeks: ptr(weeks), Z: ptr(z),
		Series: series, IP: ptr(ip), LeadTimeDays: ptr(it.lead), TargetDays: ptr(it.target),
		MOQ: ptr(it.moq), PackMultiple: ptr(it.pack)}

	fc, ok := NewForecast(series)
	if !ok {
		// FPL001. With no stock either, the item is a stockout risk (FPL009).
		var flags []string
		text := fmt.Sprintf("No history: %d week(s) of data, need 4. No suggestion.", len(series))
		if ip <= 0 {
			flags = []string{FlagStockoutRisk}
			text += " No stock and nothing on order: stockout risk."
		}
		return newRow(r, StatusSkipped, text, calc, &cost, flags)
	}
	calc.N, calc.Clipped = ptr(fc.N), fc.Values
	calc.Median, calc.MAD, calc.ClipLimit = someFloat(fc.Median), someFloat(fc.MAD), someFloat(fc.Limit)
	calc.W, calc.Sigma = ptr(fc.W), ptr(fc.Sigma)
	if fc.W == 0 {
		return newRow(r, StatusNoDemand, "Forecast is 0. No order.", calc, &cost, nil) // FPL011
	}

	lv := NewLevels(fc.W, fc.Sigma, it.lead, it.target, z)
	calc.D, calc.SS, calc.ROP, calc.OUT = ptr(lv.D), ptr(lv.SS), ptr(lv.ROP), ptr(lv.OUT)
	flags := append([]string{}, fc.Flags...)
	if ip > lv.ROP {
		text := fmt.Sprintf("Stock %d is above the reorder point %d. No order.", ip, lv.ROP)
		return newRow(r, StatusNoOrder, text, calc, &cost, flags) // FPL004
	}

	raw := lv.OUT - ip
	q1, q := OrderQty(raw, it.moq, it.pack)
	calc.Raw, calc.Q1, calc.Q = ptr(raw), ptr(q1), ptr(q)
	if q > 2*raw {
		flags = append(flags, FlagMOQDriven) // FPL005
	}
	if q != q1 {
		flags = append(flags, FlagPackRounded) // FPL006
	}
	cover := (float64(ip) - float64(lv.D*float64(it.lead))) / lv.D
	calc.CoverDays = ptr(cover)
	if Round6(cover) < 0 {
		flags = append(flags, FlagStockoutRisk) // FPL009
	}
	text := fmt.Sprintf("Forecast %.1f/week (%.2f/day), lead %d d, SS %d, IP %d, ROP %d, OUT %d, need %d, MOQ %d, pack %d, order %d.",
		fc.W, lv.D, it.lead, lv.SS, ip, lv.ROP, lv.OUT, raw, it.moq, it.pack, q)
	row := newRow(r, StatusOrder, text, calc, &cost, flags)
	row.Qty, row.WantedQty = q, q
	row.Value = cost.MulInt(q)
	row.Cover = ptr(cover)
	return row
}

// allocateCap trims the ORDER rows of one supplier to the cap, lowest cover
// first, then item id. It returns the allocated value.
func allocateCap(rows []*Row, capValue Decimal) Decimal {
	sorted := append([]*Row(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if *a.Cover != *b.Cover {
			return *a.Cover < *b.Cover
		}
		return a.Item < b.Item
	})
	remaining := capValue
	for _, row := range sorted {
		cost, pack, moq := *row.UnitCost, *row.Calc.PackMultiple, *row.Calc.MOQ
		wanted := row.WantedQty
		step := &CapStep{CapRemainingBefore: remaining.String(), Value: row.Value.String()}
		if row.Value.Cmp(remaining) <= 0 {
			step.Result = "fits"
		} else {
			affordable := int(remaining.Quo(cost)) / pack * pack
			if affordable >= moq && affordable > 0 {
				// FPL007: buy the part that fits.
				row.Status, row.Qty = StatusCapped, affordable
				row.Value = cost.MulInt(affordable)
				step.Result = fmt.Sprintf("capped to %d, shortfall %d", affordable, wanted-affordable)
				row.Rationale += fmt.Sprintf(" Capped to %d (shortfall %d).", affordable, wanted-affordable)
			} else {
				// FPL008: the rest of the cap cannot buy the MOQ and pack.
				row.Status, row.Qty, row.Value = StatusDeferred, 0, Decimal{}
				step.Result = "deferred"
				row.Rationale += fmt.Sprintf(" Deferred: cap left %s cannot buy the MOQ and pack.", remaining)
			}
		}
		remaining = remaining.Sub(row.Value)
		row.Calc.CapStep = step
	}
	return capValue.Sub(remaining)
}

// Plan runs the planner over parsed inputs.
func Plan(sales Sales, items []ItemRow, suppliers []Supplier, asOf Day, weeks int, z float64) Result {
	known := map[string]bool{}
	for _, s := range suppliers {
		known[s.Name] = true
	}
	rows := make([]*Row, 0, len(items))
	for _, it := range items {
		rows = append(rows, PlanItem(it, sales[it.Item], known, asOf, weeks, z))
	}
	res := Result{AsOf: asOf, Weeks: weeks, Z: z}
	for _, s := range suppliers {
		var mine []*Row
		uncapped := Decimal{}
		for _, r := range rows {
			if r.Supplier == s.Name && r.Status == StatusOrder {
				mine = append(mine, r)
				uncapped = uncapped.Add(r.Value)
			}
		}
		allocated := uncapped
		if s.Cap == nil {
			for _, r := range mine {
				r.Flags = append(r.Flags, FlagNoCap) // FPL012
			}
		} else {
			allocated = allocateCap(mine, *s.Cap)
		}
		res.Suppliers = append(res.Suppliers, SupplierSummary{s.Name, s.Cap, uncapped, allocated})
	}
	for _, r := range rows {
		set := map[string]bool{}
		for _, f := range r.Flags {
			set[FlagRule[f]] = true
		}
		if rule, ok := StatusRule[r.Status]; ok {
			set[rule] = true
		}
		for rule := range set {
			r.Rules = append(r.Rules, rule)
		}
		sort.Strings(r.Rules)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Supplier != rows[j].Supplier {
			return rows[i].Supplier < rows[j].Supplier
		}
		return rows[i].Item < rows[j].Item
	})
	res.Rows = rows
	return res
}

// PlanFiles loads the three input files and runs the planner.
func PlanFiles(salesPath, itemsPath, suppliersPath string, asOf Day, weeks int, z float64) (Result, error) {
	if weeks < 1 {
		return Result{}, inputErr("--weeks must be at least 1")
	}
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return Result{}, inputErr("--z must be a finite number")
	}
	sales, err := LoadSales(salesPath)
	if err != nil {
		return Result{}, err
	}
	items, err := LoadItems(itemsPath)
	if err != nil {
		return Result{}, err
	}
	sups, err := LoadSuppliers(suppliersPath)
	if err != nil {
		return Result{}, err
	}
	return Plan(sales, items, sups, asOf, weeks, z), nil
}

// ExitCode is 1 when a stockout-risk item is deferred or skipped, else 0.
func ExitCode(res Result) int {
	for _, r := range res.Rows {
		if r.HasFlag(FlagStockoutRisk) && (r.Status == StatusDeferred || r.Status == StatusSkipped) {
			return 1
		}
	}
	return 0
}
