package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"example.com/forecast-to-po-planner-go/internal/planner"
)

type goldenCase struct {
	AsOf     string  `json:"as_of"`
	Weeks    int     `json:"weeks"`
	Z        float64 `json:"z"`
	ExitCode int     `json:"exit_code"`
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func cli(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func planCLI(dir, out string, extra ...string) (int, string, string) {
	args := []string{"plan", "--sales", filepath.Join(dir, "sales.csv"), "--items", filepath.Join(dir, "items.csv"),
		"--suppliers", filepath.Join(dir, "suppliers.csv"), "--as-of", "2026-03-30", "--out", out}
	return cli(append(args, extra...)...)
}

// sameJSON compares two decoded JSON values. Numbers must be equal after
// rounding to 6 decimals; everything else must be equal.
func sameJSON(path string, a, b any) error {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return fmt.Errorf("%s: object keys differ: %v vs %v", path, keys(x), keysAny(b))
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok {
				return fmt.Errorf("%s: key %q missing", path, k)
			}
			if err := sameJSON(path+"."+k, v, w); err != nil {
				return err
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return fmt.Errorf("%s: array differs: %v vs %v", path, x, b)
		}
		for i := range x {
			if err := sameJSON(fmt.Sprintf("%s[%d]", path, i), x[i], y[i]); err != nil {
				return err
			}
		}
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return fmt.Errorf("%s: %v vs %v", path, x, b)
		}
		fx, _ := strconv.ParseFloat(string(x), 64)
		fy, _ := strconv.ParseFloat(string(y), 64)
		if planner.Round6(fx) != planner.Round6(fy) {
			return fmt.Errorf("%s: %s vs %s", path, x, y)
		}
	default:
		if a != b {
			return fmt.Errorf("%s: %v vs %v", path, a, b)
		}
	}
	return nil
}

func keys(m map[string]any) []string {
	var k []string
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

func keysAny(v any) []string {
	if m, ok := v.(map[string]any); ok {
		return keys(m)
	}
	return nil
}

func decodeJSON(t *testing.T, path string) any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

// TestGolden runs each golden case and compares every output file with the
// output of the original tool.
func TestGolden(t *testing.T) {
	cases, _ := filepath.Glob(filepath.Join("golden", "*", "case.json"))
	if len(cases) < 3 {
		t.Fatalf("found %d golden cases, want 3 or more", len(cases))
	}
	for _, cj := range cases {
		dir := filepath.Dir(cj)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			var c goldenCase
			if err := json.Unmarshal([]byte(readText(t, cj)), &c); err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			code, stdout, stderr := cli("plan", "--sales", filepath.Join(dir, "sales.csv"),
				"--items", filepath.Join(dir, "items.csv"), "--suppliers", filepath.Join(dir, "suppliers.csv"),
				"--as-of", c.AsOf, "--weeks", strconv.Itoa(c.Weeks), "--z", strconv.FormatFloat(c.Z, 'g', -1, 64),
				"--out", out)
			if code != c.ExitCode {
				t.Fatalf("exit %d, want %d; stderr %s", code, c.ExitCode, stderr)
			}
			if want := readText(t, filepath.Join(dir, "summary.txt")); stdout != want {
				t.Errorf("stdout differs:\n--- got\n%s--- want\n%s", stdout, want)
			}
			for _, name := range []string{"summary.txt", "po_suggestions.csv", "deferred.csv"} {
				got, want := readText(t, filepath.Join(out, name)), readText(t, filepath.Join(dir, name))
				if got != want {
					t.Errorf("%s differs:\n--- got\n%s--- want\n%s", name, got, want)
				}
			}
			got := decodeJSON(t, filepath.Join(out, "po_suggestions.json"))
			want := decodeJSON(t, filepath.Join(dir, "po_suggestions.json"))
			if err := sameJSON("$", got, want); err != nil {
				t.Error(err)
			}
		})
	}
}

func writeInputs(t *testing.T, sales, items, suppliers string) string {
	t.Helper()
	d := t.TempDir()
	for name, text := range map[string]string{"sales.csv": sales, "items.csv": items, "suppliers.csv": suppliers} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// salesRows gives 12 weeks of 70 for X-1, ending the week of 2026-03-23.
func salesRows() string {
	var b strings.Builder
	b.WriteString("item,week_start,qty\n")
	last := planner.MustDay("2026-03-23")
	for k := 11; k >= 0; k-- {
		fmt.Fprintf(&b, "X-1,%s,70\n", last-planner.Day(7*k))
	}
	return b.String()
}

const itemHeader = "item,supplier,on_hand,on_order,lead_time_days,target_days,moq,pack_multiple,unit_cost\n"

func TestCLIInputErrorsExit2(t *testing.T) {
	good := writeInputs(t, salesRows(), itemHeader+"X-1,SUP-A,150,0,14,30,1,1,2.50\n", "supplier,weekly_cap_value\nSUP-A,\n")
	cases := []struct {
		name    string
		sales   string
		items   string
		sups    string
		args    []string
		message string
	}{
		{"missing column", "item,week_start\nX-1,2026-03-23\n", "item,supplier\nX-1,SUP-A\n", "supplier,weekly_cap_value\nSUP-A,\n", nil, "missing column"},
		{"week not Monday", "item,week_start,qty\nX-1,2026-03-24,5\n", itemHeader, "supplier,weekly_cap_value\n", nil, "Monday"},
		{"negative qty", "item,week_start,qty\nX-1,2026-03-23,-5\n", itemHeader, "supplier,weekly_cap_value\n", nil, "qty >= 0"},
		{"duplicate week", "item,week_start,qty\nX-1,2026-03-23,5\nX-1,2026-03-23,6\n", itemHeader, "supplier,weekly_cap_value\n", nil, "duplicate item and week"},
		{"duplicate item", salesRows(), itemHeader + "X-1,SUP-A,1,0,14,30,1,1,1\nX-1,SUP-A,1,0,14,30,1,1,1\n", "supplier,weekly_cap_value\nSUP-A,\n", nil, "duplicate item X-1"},
		{"negative cap", salesRows(), itemHeader, "supplier,weekly_cap_value\nSUP-A,-1\n", nil, "negative cap"},
		{"bad cap", salesRows(), itemHeader, "supplier,weekly_cap_value\nSUP-A,lots\n", nil, "bad cap"},
		{"weeks below 1", "", "", "", []string{"--weeks", "0"}, "--weeks"},
		{"bad format", "", "", "", []string{"--format", "xml"}, "--format"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := good
			if c.sales != "" {
				d = writeInputs(t, c.sales, c.items, c.sups)
			}
			code, _, stderr := planCLI(d, t.TempDir(), c.args...)
			if code != 2 || !strings.Contains(stderr, c.message) {
				t.Fatalf("exit %d stderr %q, want 2 and %q", code, stderr, c.message)
			}
		})
	}
}

func TestCLIUsageErrorsExit2(t *testing.T) {
	cases := [][]string{
		{},
		{"generate-sample", "--out", "x"},
		{"plan", "--sales", "a.csv"},
		{"plan", "--sales", "a", "--items", "b", "--suppliers", "c", "--as-of", "2026-13-01"},
		{"explain", "--out", "x"},
	}
	for _, args := range cases {
		if code, _, _ := cli(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestCLIExitCodes(t *testing.T) {
	cases := []struct {
		name, item, capText string
		code                int
		stdout              string
	}{
		{"deferred stockout exits 1", "X-1,SUP-A,0,0,14,30,400,48,2.50", "100", 1, "DEFERRED_CAP"},
		{"clean plan exits 0", "X-1,SUP-A,150,0,14,30,1,1,2.50", "", 0, "NO_ORDER_NEEDED: 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := writeInputs(t, salesRows(), itemHeader+c.item+"\n", "supplier,weekly_cap_value\nSUP-A,"+c.capText+"\n")
			code, out, _ := planCLI(d, t.TempDir())
			if code != c.code || !strings.Contains(out, c.stdout) {
				t.Fatalf("exit %d, output:\n%s", code, out)
			}
		})
	}
}

func TestFormatOption(t *testing.T) {
	d := filepath.Join("golden", "demo")
	cases := []struct {
		format        string
		csvOK, jsonOK bool
	}{{"csv", true, false}, {"json", false, true}, {"both", true, true}}
	for _, c := range cases {
		out := t.TempDir()
		planCLI(d, out, "--format", c.format)
		_, errCSV := os.Stat(filepath.Join(out, "po_suggestions.csv"))
		_, errJSON := os.Stat(filepath.Join(out, "po_suggestions.json"))
		_, errDef := os.Stat(filepath.Join(out, "deferred.csv"))
		if (errCSV == nil) != c.csvOK || (errJSON == nil) != c.jsonOK || errDef != nil {
			t.Errorf("format %s: csv %v json %v deferred %v", c.format, errCSV, errJSON, errDef)
		}
	}
}

func TestExplainCommand(t *testing.T) {
	out := t.TempDir()
	if code, _, _ := planCLI(filepath.Join("golden", "demo"), out); code != 1 {
		t.Fatalf("plan exit %d", code)
	}
	code, text, _ := cli("explain", "--out", out, "--item", "DEMO-2022")
	if code != 0 {
		t.Fatalf("explain exit %d", code)
	}
	for _, step := range []string{"Weekly series", "Forecast W=", "SS=", "ROP=", "raw=", "Cover", "Final"} {
		if !strings.Contains(text, step) {
			t.Errorf("explain misses %q:\n%s", step, text)
		}
	}
	if code, _, _ := cli("explain", "--out", out, "--item", "NOPE"); code != 2 {
		t.Errorf("unknown item exit %d, want 2", code)
	}
	if code, _, _ := cli("explain", "--out", t.TempDir(), "--item", "DEMO-2022"); code != 2 {
		t.Errorf("missing json exit %d, want 2", code)
	}
}

func TestDemo(t *testing.T) {
	want := readText(t, filepath.Join("golden", "demo", "summary.txt"))
	t.Chdir(t.TempDir())
	code, out, stderr := cli("demo")
	if code != 1 {
		t.Fatalf("demo exit %d, want 1; stderr %s", code, stderr)
	}
	if out != want {
		t.Errorf("demo output differs:\n%s", out)
	}
	for _, f := range []string{"po_suggestions.csv", "po_suggestions.json", "deferred.csv", "summary.txt", "sample/items.csv"} {
		if _, err := os.Stat(filepath.Join("demo_out", f)); err != nil {
			t.Errorf("demo_out/%s: %v", f, err)
		}
	}
}
