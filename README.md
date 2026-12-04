# forecast-to-po-planner-go

[![ci](https://github.com/andrew-myers-collab/forecast-to-po-planner-go/actions/workflows/ci.yml/badge.svg)](https://github.com/andrew-myers-collab/forecast-to-po-planner-go/actions/workflows/ci.yml)

A Go port of the Python tool `forecast-to-po-planner`. The rules, formulas, rule IDs, rounding, output files and exit codes are the same.

## Problem

Buyers turn sales history into purchase orders by hand. They often forget the minimum order quantity (MOQ), the pack multiple and the weekly spend limit of each supplier. This tool forecasts weekly demand per item, applies a days-on-hand target, rounds with the MOQ and pack rules, and trims the result to a weekly cap per supplier. Each row says why the item was ordered, capped, deferred or skipped.

## Quick start

Go 1.24 or newer. Standard library only.

```
go run . demo
go test ./...
```

The demo writes the synthetic sample and the results to `demo_out/`. It exits with code 1 on purpose (see rule FPL009).

Commands:

```
go run . plan --sales F --items F --suppliers F --as-of YYYY-MM-DD
              [--weeks 12] [--z 1.65] [--out DIR] [--format csv|json|both]
go run . explain --out DIR --item ID
go run . demo
```

Exit codes: 0 ok. 1 at least one stockout-risk item is deferred or skipped. 2 input error.

Input files:

- `sales.csv`: `item,week_start,qty` (Monday dates, `qty >= 0`)
- `items.csv`: `item,supplier,on_hand,on_order,lead_time_days,target_days,moq,pack_multiple,unit_cost`
- `suppliers.csv`: `supplier,weekly_cap_value` (empty = no cap)

Output files in `--out`: `po_suggestions.csv`, `po_suggestions.json`, `deferred.csv`, `summary.txt`. The `explain` command reads `po_suggestions.json`.

## Sample output

This is `golden/demo/summary.txt` (shortened). It is the output of the original on the demo data. `go run . demo` must print the same bytes; the test `TestDemo` checks this in CI.

```
As-of 2026-03-30  history 2026-01-05 to 2026-03-29 (12 weeks)  z=1.65
Supplier SUP-B  cap 40376  uncapped 80752.68  allocated 40375.41
  DEMO-2008  qty 145  value 1432.60  ORDER  LOW_CONF
  DEMO-2020  qty 500  value 5855.00  ORDER  MOQ_DRIVEN
  DEMO-2028  qty 687  value 7927.98  ORDER  STOCKOUT_RISK
  DEMO-2035  qty 2  value 12.06  CAPPED  -
  DEMO-2038  qty 345  value 6848.25  CAPPED  -
Status counts:
  CAPPED: 2
  DEFERRED_CAP: 3
  ERROR: 2
  NO_DEMAND: 2
  NO_ORDER_NEEDED: 6
  ORDER: 22
  SKIPPED_NO_HISTORY: 3
Deferred items: DEMO-2002, DEMO-2018, DEMO-2032
First stockout risk DEMO-2004: No history: 2 week(s) of data, need 4. No suggestion. No stock and nothing on order: stockout risk.
```

## Formulas

History window: the `--weeks` complete weeks that end before the Monday on or before `--as-of`. A missing week after the first recorded week counts as 0. `n` is the number of weeks from the first recorded week to the window end.

- Forecast: `W = sum(i * q_i) / sum(i)`, i = 1..n, newest week heaviest, on clipped values. For `4 <= n < 8` the plain mean is used.
- Outlier clip (n >= 8): `med` is the median, `mad` the median of `|q - med|`. If `mad > 0`, cap each week at `med + 3 * 1.4826 * mad`.
- Daily rate `d = W / 7`. `sigma` is the sample standard deviation (n-1) of the clipped weeks.
- Safety stock: `SS = ceil(z * sigma * sqrt(L / 7))`.
- Inventory position `IP = on_hand + on_order`. Reorder point `ROP = ceil(d * L + SS)`. Order-up-to `OUT = ceil(d * (L + target_days) + SS)`.
- Order: if `IP > ROP`, no order. Else `raw = OUT - IP`, `q1 = max(raw, moq)`, `q = ceil(q1 / pack) * pack`.
- Rounding: every ceil is `ceil(round(x, 6))`. Demand uses float64. Money uses an exact decimal type.
- Cap: per supplier, sort order lines by `cover = (IP - d * L) / d` (lowest first), then item id. If `q * unit_cost <= remaining`, keep it. Else buy `floor(remaining / unit_cost / pack) * pack`. If that is at least `moq` and above 0, the line is CAPPED. Otherwise it is DEFERRED_CAP. A later, cheaper line can still fit.

## Rule table

| Rule | Condition | Result |
|---|---|---|
| FPL001 | `n < 4` or no sales rows | SKIPPED_NO_HISTORY |
| FPL002 | `4 <= n < 8` | plan with mean, flag LOW_CONF |
| FPL003 | `n >= 8`, `mad > 0`, a week above the clip limit | flag OUTLIER_CLIPPED |
| FPL004 | `IP > ROP` | NO_ORDER_NEEDED |
| FPL005 | `q > 2 * raw` | flag MOQ_DRIVEN |
| FPL006 | `q != q1` | flag PACK_ROUNDED |
| FPL007 | cap allows a partial quantity of at least `moq` | CAPPED |
| FPL008 | cap allows less than `moq` or 0 | DEFERRED_CAP |
| FPL009 | `cover < 0`, or SKIPPED_NO_HISTORY with `IP <= 0` | flag STOCKOUT_RISK |
| FPL010 | pack <= 0, moq < 0, negative stock or cost, unknown supplier, unreadable number | ERROR (other items run) |
| FPL011 | `W == 0` | NO_DEMAND |
| FPL012 | supplier cap is empty | flag NO_CAP |

## Design notes

- `internal/planner`: input loading, forecast, policy levels, order rounding and the supplier cap. `internal/report`: summary text, CSV, JSON and `explain`. `main.go`: the command line and the embedded demo data.
- Money is a small exact decimal type (`int64` coefficient plus a scale). It keeps the scale of its inputs, so values print like the original (`1080.00`, `5132.4`, `720`).
- Numbers match the original to the last bit where it is practical:
  - Sums use Neumaier compensation, the method of Python's built-in `sum`.
  - The standard deviation uses exact rational arithmetic (`math/big`) and one rounding, like Python's `statistics.stdev`.
  - `round(x, 6)` is done with exact decimal formatting (`strconv`).
  - Products in `a*b + c` are converted to `float64` explicitly, so the compiler cannot fuse them into one FMA operation.
- JSON `calc` keys appear only for the steps that a row reached, as in the original. Absent and `null` are different (for example `median` is `null` when `n < 8`).
- Golden files: `golden/<case>/` holds the inputs, `case.json` (as-of, weeks, z, exit code) and the four output files of the original. `TestGolden` runs each case and requires equal text for `summary.txt`, `po_suggestions.csv` and `deferred.csv`, and equal JSON with numbers equal after rounding to 6 decimals. Cases: `demo` (the demo sample), `seed6`, `seed9_w8_z2` (other as-of date, `--weeks 8 --z 2`) and `custom` (hand-written edge cases: decimal scales, partial caps, a supplier with a cap and no orders, error rows, gaps and a spike).
- Tests are table-driven and port the tests of the original.

## Differences from the original

- `generate-sample` is left out. The original builds its sample with Python's random generator, which Go cannot reproduce. The demo uses the fixed sample in `golden/demo/` (embedded in the binary), so the demo output is the same.
- `planted.json` and the tests that compare the plan with it are left out, for the same reason. The golden cases cover those rules.
- `explain` prints the same steps, but number text can differ a little (for example the median prints as `10` or `10.5` without Python type information).
- Unit costs and caps must be plain decimals (`12`, `2.50`, `.5`). Exponent forms such as `1E+2`, and `_` digit separators, are rejected as unreadable (FPL010 for a cost, exit 2 for a cap). The original accepts them.
- `--as-of` and `week_start` must be `YYYY-MM-DD`. Python 3.11+ also accepts other ISO forms.
- Output files always use LF line ends. The original writes `summary.txt` and `po_suggestions.json` with the line ends of the platform.
- A sales row with a missing `qty` field is an input error (exit 2). The original stops with a Python traceback.
- `--z` must be a finite number.

## Limits

Single-week plan only. No roll-forward, seasonality, price breaks, multi-echelon stock, PO sending or ERP access. The forecast is a weighted mean, not a statistical model. Safety stock uses demand variance only, not lead-time variance. Money values use `int64`, so a value with more than about 18 digits overflows.

All data is synthetic.

## License

MIT. See [LICENSE](LICENSE).
