package planner

import (
	"math"
	"reflect"
	"strconv"
	"testing"
)

var (
	asOf = MustDay("2026-03-30") // a Monday
	last = MustDay("2026-03-23")
)

// weekly maps a series (oldest first) to weeks that end at last.
func weekly(series []int) map[Day]int {
	n := len(series)
	m := map[Day]int{}
	for k, q := range series {
		m[last-Day(7*(n-1-k))] = q
	}
	return m
}

func repeat(v, n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = v
	}
	return s
}

// item returns a default item with fields changed by key/value pairs.
func mkItem(name string, mods map[string]string) ItemRow {
	it := ItemRow{Item: name, Supplier: "SUP-A", OnHand: "100", OnOrder: "0", LeadTimeDays: "14",
		TargetDays: "30", MOQ: "1", PackMultiple: "1", UnitCost: "2.50"}
	for k, v := range mods {
		switch k {
		case "supplier":
			it.Supplier = v
		case "on_hand":
			it.OnHand = v
		case "on_order":
			it.OnOrder = v
		case "moq":
			it.MOQ = v
		case "pack_multiple":
			it.PackMultiple = v
		case "unit_cost":
			it.UnitCost = v
		default:
			panic("unknown field " + k)
		}
	}
	return it
}

func runOne(series []int, capValue *Decimal, mods map[string]string) *Row {
	res := Plan(Sales{"X-1": weekly(series)}, []ItemRow{mkItem("X-1", mods)},
		[]Supplier{{"SUP-A", capValue}}, asOf, 12, 1.65)
	return res.Rows[0]
}

type spec struct {
	name, onHand, cost, moq, pack string
}

// capRun plans items with 70 units per week against one capped supplier.
func capRun(specs []spec, capText string) Result {
	sales := Sales{}
	var items []ItemRow
	for _, s := range specs {
		sales[s.name] = weekly(repeat(70, 12))
		items = append(items, mkItem(s.name, map[string]string{"on_hand": s.onHand, "unit_cost": s.cost,
			"moq": s.moq, "pack_multiple": s.pack}))
	}
	c := MustDecimal(capText)
	return Plan(sales, items, []Supplier{{"SUP-A", &c}}, asOf, 12, 1.65)
}

func statuses(res Result) map[string]string {
	m := map[string]string{}
	for _, r := range res.Rows {
		m[r.Item] = r.Status
	}
	return m
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

func mustForecast(t *testing.T, series []int) Forecast {
	t.Helper()
	fc, ok := NewForecast(series)
	if !ok {
		t.Fatalf("no forecast for %v", series)
	}
	return fc
}

func TestForecastConstant(t *testing.T) {
	if w := mustForecast(t, repeat(70, 12)).W; !near(w, 70) {
		t.Fatalf("W = %v", w)
	}
}

func TestForecastNewestWeighsMost(t *testing.T) {
	up := mustForecast(t, append(repeat(10, 11), 100)).W
	down := mustForecast(t, append([]int{100}, repeat(10, 11)...)).W
	if up <= down {
		t.Fatalf("up %v <= down %v", up, down)
	}
	if want := (10.0*66 + 12*100) / 78; !near(up, want) {
		t.Fatalf("up = %v, want %v", up, want)
	}
}

func TestHistoryMissingWeeksCountAsZero(t *testing.T) {
	w := weekly(repeat(10, 8))
	delete(w, last-21)
	if got := History(w, asOf, 12); !reflect.DeepEqual(got, []int{10, 10, 10, 10, 0, 10, 10, 10}) {
		t.Fatalf("got %v", got)
	}
}

func TestHistoryWindowEdge(t *testing.T) {
	w := map[Day]int{last: 5, last + 7: 99} // the week of 2026-03-30 is not complete
	if got := History(w, asOf, 12); !reflect.DeepEqual(got, []int{5}) {
		t.Fatalf("got %v", got)
	}
	if got := WindowEnd(MustDay("2026-04-01")); got != asOf {
		t.Fatalf("window end %v", got)
	}
}

func TestHistoryWindowLimit(t *testing.T) {
	if n := len(History(weekly(repeat(1, 20)), asOf, 12)); n != 12 {
		t.Fatalf("n = %d", n)
	}
	if got := History(map[Day]int{}, asOf, 12); got == nil || len(got) != 0 {
		t.Fatalf("empty history must be an empty, non-nil slice: %v", got)
	}
}

func TestOutlierSpikeClipped(t *testing.T) {
	fc := mustForecast(t, []int{10, 11, 9, 10, 12, 10, 11, 10, 9, 10, 11, 1000})
	if !reflect.DeepEqual(fc.Flags, []string{FlagOutlierClipped}) {
		t.Fatalf("flags %v", fc.Flags)
	}
	for _, v := range fc.Values {
		if v >= 30 {
			t.Fatalf("value %v not clipped", v)
		}
	}
}

func TestOutlierMADZeroNoClip(t *testing.T) {
	fc := mustForecast(t, append(repeat(10, 11), 1000))
	if fc.MAD == nil || *fc.MAD != 0 || fc.Limit != nil || len(fc.Flags) != 0 {
		t.Fatalf("mad %v limit %v flags %v", fc.MAD, fc.Limit, fc.Flags)
	}
	if fc.Values[11] != 1000 {
		t.Fatalf("last value %v", fc.Values[11])
	}
}

func TestClipFormula(t *testing.T) {
	fc := mustForecast(t, []int{10, 12, 8, 10, 11, 9, 10, 10, 50}) // median 10, mad 1
	want := 10 + 3*1.4826*1
	if fc.Limit == nil || !near(*fc.Limit, want) || !near(fc.Values[8], want) {
		t.Fatalf("limit %v values %v", fc.Limit, fc.Values)
	}
}

func TestHistoryLengthRules(t *testing.T) {
	cases := []struct {
		name    string
		series  []int
		ok      bool
		lowConf bool
	}{
		{"n3 skipped", repeat(5, 3), false, false},
		{"n4 low confidence", []int{5, 6, 7, 8}, true, true},
		{"n7 low confidence", repeat(5, 7), true, true},
		{"n8 normal", repeat(5, 8), true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fc, ok := NewForecast(c.series)
			if ok != c.ok {
				t.Fatalf("ok = %v", ok)
			}
			low := false
			for _, f := range fc.Flags {
				low = low || f == FlagLowConf
			}
			if low != c.lowConf {
				t.Fatalf("flags %v", fc.Flags)
			}
		})
	}
}

func TestLowConfIsPlainMean(t *testing.T) {
	if w := mustForecast(t, []int{4, 8, 12, 16}).W; !near(w, 10) {
		t.Fatalf("W = %v", w)
	}
}

func TestWorkedExample(t *testing.T) {
	r := runOne(repeat(70, 12), nil, map[string]string{"on_hand": "100", "moq": "400", "pack_multiple": "48"})
	c := r.Calc
	got := []int{*c.ROP, *c.OUT, *c.Raw, *c.Q1}
	if !reflect.DeepEqual(got, []int{140, 440, 340, 400}) || r.Qty != 432 {
		t.Fatalf("ROP/OUT/raw/q1 %v qty %d", got, r.Qty)
	}
	if r.Value.String() != "1080.00" {
		t.Fatalf("value %s", r.Value)
	}
}

func TestLevels(t *testing.T) {
	cases := []struct {
		name          string
		w, sigma      float64
		ss, rop, outL int
	}{
		{"safety stock 24", 70, 10, 24, 164, 464},
		{"ceil of 142.0 and 446.28", 71, 0, 0, 142, 447},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lv := NewLevels(c.w, c.sigma, 14, 30, 1.65)
			if lv.SS != c.ss || lv.ROP != c.rop || lv.OUT != c.outL {
				t.Fatalf("got %+v", lv)
			}
		})
	}
}

func TestCeil6RemovesFloatNoise(t *testing.T) {
	cases := map[float64]int{5.0000001: 5, 5.000001: 6, 5: 5, 0: 0, 140.0000000001: 140}
	for x, want := range cases {
		if got := Ceil6(x); got != want {
			t.Errorf("Ceil6(%v) = %d, want %d", x, got, want)
		}
	}
}

func TestOrderQty(t *testing.T) {
	cases := []struct{ raw, moq, pack, q1, q int }{
		{340, 400, 48, 400, 432}, // MOQ first, then pack
		{10, 100, 24, 100, 120},  // MOQ not a pack multiple
		{500, 100, 12, 500, 504}, // raw above MOQ
		{48, 1, 48, 48, 48},      // exact pack
	}
	for _, c := range cases {
		q1, q := OrderQty(c.raw, c.moq, c.pack)
		if q1 != c.q1 || q != c.q {
			t.Errorf("OrderQty(%d,%d,%d) = %d,%d", c.raw, c.moq, c.pack, q1, q)
		}
	}
}

func TestOrderQtyNeverBelowMOQ(t *testing.T) {
	for raw := 1; raw < 200; raw += 7 {
		for _, mp := range [][2]int{{50, 12}, {7, 5}, {100, 100}} {
			if _, q := OrderQty(raw, mp[0], mp[1]); q < mp[0] || q%mp[1] != 0 {
				t.Fatalf("raw %d moq %d pack %d -> %d", raw, mp[0], mp[1], q)
			}
		}
	}
}

func TestRules(t *testing.T) {
	big := MustDecimal("1000000")
	cases := []struct {
		name    string
		series  []int
		capV    *Decimal
		mods    map[string]string
		status  string
		flag    string // must be present
		notFlag string // must be absent
		rules   []string
	}{
		{"FPL001 short history", repeat(5, 3), nil, nil, StatusSkipped, "", "", []string{"FPL001"}},
		{"FPL001 no sales rows", []int{}, nil, nil, StatusSkipped, "", "", nil},
		{"FPL002 low confidence", repeat(50, 5), nil, nil, "", FlagLowConf, "", nil},
		{"FPL003 outlier", []int{10, 12, 8, 10, 11, 9, 10, 10, 500}, nil, nil, "", FlagOutlierClipped, "", nil},
		{"FPL004 stock above ROP", repeat(70, 12), nil, map[string]string{"on_hand": "700"}, StatusNoOrder, "", "", nil},
		{"FPL004 boundary at ROP orders", repeat(70, 12), nil, map[string]string{"on_hand": "140"}, StatusOrder, "", FlagStockoutRisk, nil},
		{"FPL004 boundary above ROP", repeat(70, 12), nil, map[string]string{"on_hand": "141"}, StatusNoOrder, "", "", nil},
		{"FPL005 MOQ driven", repeat(20, 12), nil, map[string]string{"on_hand": "0", "moq": "500"}, "", FlagMOQDriven, "", nil},
		{"FPL006 pack rounded", repeat(70, 12), nil, map[string]string{"pack_multiple": "24"}, "", FlagPackRounded, "", nil},
		{"FPL009 stockout risk", repeat(70, 12), nil, map[string]string{"on_hand": "0"}, StatusOrder, FlagStockoutRisk, "", nil},
		{"FPL011 no demand", repeat(0, 12), nil, nil, StatusNoDemand, "", "", []string{"FPL011"}},
		{"FPL012 no cap", repeat(70, 12), nil, nil, StatusOrder, FlagNoCap, "", []string{"FPL009", "FPL012"}},
		{"FPL012 not with a cap", repeat(70, 12), &big, nil, StatusOrder, "", FlagNoCap, []string{"FPL009"}},
		{"skipped without stock is risk", repeat(5, 2), nil, map[string]string{"on_hand": "0"}, StatusSkipped, FlagStockoutRisk, "", []string{"FPL001", "FPL009"}},
		{"skipped with stock is no risk", repeat(5, 2), nil, map[string]string{"on_hand": "10"}, StatusSkipped, "", FlagStockoutRisk, nil},
		{"on order counts in IP", repeat(70, 12), nil, map[string]string{"on_hand": "0", "on_order": "700"}, StatusNoOrder, "", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runOne(c.series, c.capV, c.mods)
			if c.status != "" && r.Status != c.status {
				t.Fatalf("status %s, want %s", r.Status, c.status)
			}
			if c.flag != "" && !r.HasFlag(c.flag) {
				t.Fatalf("flags %v miss %s", r.Flags, c.flag)
			}
			if c.notFlag != "" && r.HasFlag(c.notFlag) {
				t.Fatalf("flags %v have %s", r.Flags, c.notFlag)
			}
			if c.rules != nil && !reflect.DeepEqual(r.Rules, c.rules) {
				t.Fatalf("rules %v, want %v", r.Rules, c.rules)
			}
		})
	}
}

func TestFPL010Variants(t *testing.T) {
	cases := []struct {
		mods    map[string]string
		problem string
	}{
		{map[string]string{"pack_multiple": "0"}, "pack_multiple <= 0"},
		{map[string]string{"moq": "-1"}, "moq < 0"},
		{map[string]string{"on_hand": "-1"}, "on_hand < 0"},
		{map[string]string{"on_order": "-1"}, "on_order < 0"},
		{map[string]string{"unit_cost": "-1"}, "unit_cost < 0"},
		{map[string]string{"supplier": "NOPE"}, "unknown supplier"},
		{map[string]string{"on_hand": "abc"}, "unreadable number"},
		{map[string]string{"unit_cost": "NaN"}, "unreadable number"},
	}
	for _, c := range cases {
		r := runOne(repeat(70, 12), nil, c.mods)
		if r.Status != StatusError || r.UnitCost != nil || !reflect.DeepEqual(r.Calc.Problems, []string{c.problem}) {
			t.Errorf("%v: status %s problems %v", c.mods, r.Status, r.Calc.Problems)
		}
		if !reflect.DeepEqual(r.Rules, []string{"FPL010"}) {
			t.Errorf("%v: rules %v", c.mods, r.Rules)
		}
	}
}

func TestFPL007AndFPL008(t *testing.T) {
	res := capRun([]spec{{"A", "0", "1.00", "1", "1"}, {"B", "100", "10.00", "100", "1"}}, "500")
	if st := statuses(res); st["A"] != StatusOrder || st["B"] != StatusDeferred {
		t.Fatalf("statuses %v", st)
	}
	if st := statuses(capRun([]spec{{"A", "0", "1.00", "1", "1"}}, "100")); st["A"] != StatusCapped {
		t.Fatalf("statuses %v", st)
	}
}

func TestCapEdges(t *testing.T) {
	cases := []struct {
		name, cost, pack, capText string
		status                    string
		qty                       int
	}{
		{"exact fit", "2.50", "1", "850", StatusOrder, 340},
		{"one cent over", "2.50", "1", "849.99", StatusCapped, 339},
		{"partial pack", "2.50", "12", "800", StatusCapped, 312},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := capRun([]spec{{"A", "100", c.cost, "1", c.pack}}, c.capText).Rows[0]
			if r.Status != c.status || r.Qty != c.qty {
				t.Fatalf("status %s qty %d", r.Status, r.Qty)
			}
			if r.Value.Cmp(MustDecimal(c.capText)) > 0 {
				t.Fatalf("value %s above cap", r.Value)
			}
		})
	}
}

func TestLowerItemFitsAfterDefer(t *testing.T) {
	res := capRun([]spec{{"A", "0", "1.00", "1", "1"}, {"B", "100", "10.00", "400", "1"}, {"C", "120", "0.10", "1", "1"}}, "500")
	if st := statuses(res); st["B"] != StatusDeferred || st["C"] != StatusOrder {
		t.Fatalf("statuses %v", st)
	}
}

func TestSumNeverAboveCap(t *testing.T) {
	var specs []spec
	for k := 1; k <= 5; k++ {
		specs = append(specs, spec{"I" + strconv.Itoa(k), strconv.Itoa(k * 10), "3.33", "5", "6"})
	}
	for _, capText := range []string{"1", "37.5", "400", "999.99", "5000"} {
		res := capRun(specs, capText)
		total := Decimal{}
		for _, r := range res.Rows {
			total = total.Add(r.Value)
		}
		if total.Cmp(MustDecimal(capText)) > 0 || total.Cmp(res.Suppliers[0].Allocated) != 0 {
			t.Errorf("cap %s: total %s allocated %s", capText, total, res.Suppliers[0].Allocated)
		}
	}
}

func TestPriority(t *testing.T) {
	cases := []struct {
		name    string
		specs   []spec
		capText string
		want    map[string]string
	}{
		{"lower cover first", []spec{{"A", "120", "1.00", "1", "1"}, {"B", "20", "1.00", "1", "1"}}, "450",
			map[string]string{"A": StatusCapped, "B": StatusOrder}},
		{"ties by item id", []spec{{"B", "100", "1.00", "1", "1"}, {"A", "100", "1.00", "1", "1"}}, "340",
			map[string]string{"A": StatusOrder, "B": StatusDeferred}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if st := statuses(capRun(c.specs, c.capText)); !reflect.DeepEqual(st, c.want) {
				t.Fatalf("statuses %v", st)
			}
		})
	}
}

func TestBadRowOthersContinue(t *testing.T) {
	items := []ItemRow{mkItem("X-1", map[string]string{"pack_multiple": "0"}), mkItem("X-2", nil)}
	sales := Sales{"X-1": weekly(repeat(70, 12)), "X-2": weekly(repeat(70, 12))}
	res := Plan(sales, items, []Supplier{{"SUP-A", nil}}, asOf, 12, 1.65)
	if res.Rows[0].Status != StatusError || res.Rows[1].Status != StatusOrder {
		t.Fatalf("statuses %s %s", res.Rows[0].Status, res.Rows[1].Status)
	}
}

func TestExitCode(t *testing.T) {
	c := MustDecimal("100")
	deferred := Plan(Sales{"X-1": weekly(repeat(70, 12))},
		[]ItemRow{mkItem("X-1", map[string]string{"on_hand": "0", "moq": "400", "pack_multiple": "48"})},
		[]Supplier{{"SUP-A", &c}}, asOf, 12, 1.65)
	if deferred.Rows[0].Status != StatusDeferred || ExitCode(deferred) != 1 {
		t.Fatalf("status %s exit %d", deferred.Rows[0].Status, ExitCode(deferred))
	}
	clean := Plan(Sales{"X-1": weekly(repeat(70, 12))}, []ItemRow{mkItem("X-1", map[string]string{"on_hand": "150"})},
		[]Supplier{{"SUP-A", nil}}, asOf, 12, 1.65)
	if ExitCode(clean) != 0 {
		t.Fatalf("exit %d", ExitCode(clean))
	}
}

func TestStdevAndFsum(t *testing.T) {
	if got, want := stdev([]float64{2, 4, 4, 4, 5, 5, 7, 9}), math.Sqrt(32.0/7); math.Abs(got-want) > 1e-12 {
		t.Fatalf("stdev %v, want %v", got, want)
	}
	if got := stdev(repeatF(70, 12)); got != 0 {
		t.Fatalf("stdev of constant %v", got)
	}
	if got := fsum(repeatF(0.1, 10)); got != 1.0 {
		t.Fatalf("fsum = %v, want 1 (compensated sum)", got)
	}
}

func repeatF(v float64, n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = v
	}
	return s
}
