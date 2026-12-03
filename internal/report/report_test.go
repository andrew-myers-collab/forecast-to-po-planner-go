package report

import (
	"encoding/json"
	"strings"
	"testing"

	"example.com/forecast-to-po-planner-go/internal/planner"
)

func TestPyFloat(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{1.65, "1.65"}, {2, "2.0"}, {157, "157.0"}, {0, "0.0"}, {279.2472, "279.2472"},
		{1e16, "1e+16"}, {1.5e-5, "1.5e-05"}, {0.0001, "0.0001"}, {-3.5, "-3.5"},
	}
	for _, c := range cases {
		if got := PyFloat(c.in); got != c.want {
			t.Errorf("PyFloat(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCSVLineQuoting(t *testing.T) {
	got := csvLine("a", "b,c", `say "hi"`, "", "x;y")
	want := `a,"b,c","say ""hi""",,x;y` + "\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// sample plans four items: an order, a low-confidence order, a skipped
// item and an error row.
func sample() planner.Result {
	last := planner.MustDay("2026-03-23")
	weeks := func(n, q int) map[planner.Day]int {
		m := map[planner.Day]int{}
		for k := 0; k < n; k++ {
			m[last-planner.Day(7*k)] = q
		}
		return m
	}
	row := func(name, onHand, pack string) planner.ItemRow {
		return planner.ItemRow{Item: name, Supplier: "SUP-A", OnHand: onHand, OnOrder: "0", LeadTimeDays: "14",
			TargetDays: "30", MOQ: "1", PackMultiple: pack, UnitCost: "2.50"}
	}
	sales := planner.Sales{"A-1": weeks(12, 70), "A-2": weeks(5, 70), "A-3": weeks(2, 5)}
	items := []planner.ItemRow{row("A-1", "100", "24"), row("A-2", "100", "1"), row("A-3", "0", "1"), row("A-4", "1", "0")}
	return planner.Plan(sales, items, []planner.Supplier{{Name: "SUP-A"}}, planner.MustDay("2026-03-30"), 12, 1.65)
}

func TestSummaryLines(t *testing.T) {
	s := Summary(sample())
	for _, want := range []string{
		"As-of 2026-03-30  history 2026-01-05 to 2026-03-29 (12 weeks)  z=1.65\n",
		"Supplier SUP-A  cap none  uncapped ",
		"  A-1  qty 360  value 900.00  ORDER  PACK_ROUNDED,STOCKOUT_RISK,NO_CAP\n",
		"  SKIPPED_NO_HISTORY: 1\n",
		"Deferred items: none\n",
		"ERROR A-4: Bad data: pack_multiple <= 0.\n",
		"First stockout risk A-1: ",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("summary misses %q:\n%s", want, s)
		}
	}
}

func TestJSONKeysFollowSteps(t *testing.T) {
	data, err := JSON(sample())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Suppliers map[string]map[string]any `json:"suppliers"`
		Rows      []map[string]any          `json:"rows"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if c := doc.Suppliers["SUP-A"]["cap"]; c != nil {
		t.Fatalf("cap %v, want null", c)
	}
	byItem := map[string]map[string]any{}
	for _, r := range doc.Rows {
		byItem[r["item"].(string)] = r
	}
	calc := func(item string) map[string]any { return byItem[item]["calc"].(map[string]any) }
	if v, ok := calc("A-2")["median"]; !ok || v != nil {
		t.Errorf("low-confidence row: median %v present %v, want null", v, ok)
	}
	if _, ok := calc("A-3")["n"]; ok {
		t.Error("skipped row must not have n")
	}
	if s, ok := calc("A-3")["series"].([]any); !ok || len(s) != 2 {
		t.Errorf("skipped row series %v", calc("A-3")["series"])
	}
	if len(calc("A-4")) != 1 || byItem["A-4"]["unit_cost"] != nil {
		t.Errorf("error row calc %v unit_cost %v", calc("A-4"), byItem["A-4"]["unit_cost"])
	}
	if byItem["A-1"]["value"] != "900.00" || byItem["A-1"]["cover"] == nil {
		t.Errorf("order row value %v cover %v", byItem["A-1"]["value"], byItem["A-1"]["cover"])
	}
}

func TestExplainSteps(t *testing.T) {
	data, err := JSON(sample())
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Rows []SavedRow }
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"A-1": {"Weekly series", "Forecast W=70.0000/week", "SS=", "ROP=140", "raw=OUT-IP=340", "Cover before delivery: -4.00 days", "Final: status ORDER  qty 360  value 900.00"},
		"A-2": {"median=None mad=None limit=None", "LOW_CONF"},
		"A-3": {"3. n < 4: no history. Stock position IP=0.", "stockout risk"},
		"A-4": {"Bad data: pack_multiple <= 0"},
	}
	for _, r := range saved.Rows {
		text := Explain(r)
		for _, w := range want[r.Item] {
			if !strings.Contains(text, w) {
				t.Errorf("%s: explain misses %q:\n%s", r.Item, w, text)
			}
		}
	}
}
