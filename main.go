// Command forecast-to-po-planner-go turns weekly sales history into
// suggested purchase orders with MOQ, pack and supplier cap rules.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.com/forecast-to-po-planner-go/internal/planner"
	"example.com/forecast-to-po-planner-go/internal/report"
)

// The demo uses the synthetic inputs of the "demo" golden case.
//
//go:embed golden/demo/sales.csv golden/demo/items.csv golden/demo/suppliers.csv
var demoFiles embed.FS

const (
	demoAsOf = "2026-03-30"
	usage    = `usage:
  forecast-to-po-planner-go plan --sales F --items F --suppliers F --as-of YYYY-MM-DD
                                 [--weeks 12] [--z 1.65] [--out DIR] [--format csv|json|both]
  forecast-to-po-planner-go explain --out DIR --item ID
  forecast-to-po-planner-go demo
`
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// planArgs are the options of the plan command.
type planArgs struct {
	sales, items, suppliers, asOf, out, format string
	weeks                                      int
	z                                          float64
}

// run executes one command and returns the exit code:
// 0 ok, 1 a stockout-risk item is deferred or skipped, 2 input error.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	code := 0
	switch args[0] {
	case "plan":
		var p planArgs
		if p, err = parsePlan(args[1:], stderr); err == nil {
			code, err = plan(p, stdout)
		}
	case "explain":
		err = explain(args[1:], stdout, stderr)
	case "demo":
		code, err = demo(stdout)
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return 2
	}
	return code
}

func parsePlan(args []string, stderr io.Writer) (planArgs, error) {
	var p planArgs
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&p.sales, "sales", "", "sales.csv path")
	fs.StringVar(&p.items, "items", "", "items.csv path")
	fs.StringVar(&p.suppliers, "suppliers", "", "suppliers.csv path")
	fs.StringVar(&p.asOf, "as-of", "", "plan date YYYY-MM-DD")
	fs.IntVar(&p.weeks, "weeks", 12, "history weeks")
	fs.Float64Var(&p.z, "z", 1.65, "service factor")
	fs.StringVar(&p.out, "out", "out", "output folder")
	fs.StringVar(&p.format, "format", "both", "csv, json or both")
	if err := fs.Parse(args); err != nil {
		return p, err
	}
	var missing []string
	for _, o := range []struct{ name, v string }{{"--sales", p.sales}, {"--items", p.items}, {"--suppliers", p.suppliers}, {"--as-of", p.asOf}} {
		if o.v == "" {
			missing = append(missing, o.name)
		}
	}
	if len(missing) > 0 {
		return p, &planner.InputError{Msg: "missing option(s): " + strings.Join(missing, ", ")}
	}
	if p.format != "csv" && p.format != "json" && p.format != "both" {
		return p, &planner.InputError{Msg: "--format must be csv, json or both"}
	}
	return p, nil
}

func plan(p planArgs, stdout io.Writer) (int, error) {
	asOf, err := planner.ParseDay(p.asOf)
	if err != nil {
		return 2, &planner.InputError{Msg: "bad date: " + p.asOf}
	}
	res, err := planner.PlanFiles(p.sales, p.items, p.suppliers, asOf, p.weeks, p.z)
	if err != nil {
		return 2, err
	}
	if err := report.Write(res, p.out, p.format); err != nil {
		return 2, err
	}
	fmt.Fprint(stdout, report.Summary(res))
	return planner.ExitCode(res), nil
}

func explain(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "output folder of a plan run")
	item := fs.String("item", "", "item id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" || *item == "" {
		return &planner.InputError{Msg: "explain needs --out and --item"}
	}
	row, err := report.LoadRow(*out, *item)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, report.Explain(row))
	return nil
}

// demo writes the synthetic sample to demo_out/sample and plans it.
func demo(stdout io.Writer) (int, error) {
	data := filepath.Join("demo_out", "sample")
	if err := os.MkdirAll(data, 0o755); err != nil {
		return 2, err
	}
	for _, name := range []string{"sales.csv", "items.csv", "suppliers.csv"} {
		b, err := demoFiles.ReadFile("golden/demo/" + name)
		if err != nil {
			return 2, err
		}
		if err := os.WriteFile(filepath.Join(data, name), b, 0o644); err != nil {
			return 2, err
		}
	}
	return plan(planArgs{
		sales: filepath.Join(data, "sales.csv"), items: filepath.Join(data, "items.csv"),
		suppliers: filepath.Join(data, "suppliers.csv"), asOf: demoAsOf,
		weeks: 12, z: 1.65, out: "demo_out", format: "both",
	}, stdout)
}
