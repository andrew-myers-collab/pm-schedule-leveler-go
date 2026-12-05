# pm-schedule-leveler-go

[![ci](https://github.com/andrew-myers-collab/pm-schedule-leveler-go/actions/workflows/ci.yml/badge.svg)](https://github.com/andrew-myers-collab/pm-schedule-leveler-go/actions/workflows/ci.yml)

Preventive maintenance (PM) tasks fall due by calendar or by run hours, so the weekly work load jumps up and down. Some weeks need more craft hours than exist, and other weeks are empty. This tool calculates the next due date and tolerance window of each PM task from calendar intervals and run-hour meter readings. It moves each occurrence to the least-loaded week inside its window, and prints the leveled schedule plus overdue and upcoming reports.

This is a Go port of the Python tool `pm-schedule-leveler`. It has the same rules, rule IDs, rounding, output fields and exit codes, and gives the same output on the same synthetic data. Go standard library only.

## Quick start

```
go run . demo
go run . level --data samples/plant --today 2026-12-01 --weeks 12
go test ./...
```

Commands (all take `--data DIR`, `--today YYYY-MM-DD`, `--format text|json|csv`):

| Command | What it does | Exit code |
|---|---|---|
| `due` | One row per task: basis, nominal due, window, status | 0 |
| `overdue` | Late tasks, oldest first, with `days_late` (today minus nominal due) | 1 if any late, else 0 |
| `upcoming [--days N]` | Occurrences with nominal due in [today, today + N] (default 30) | 0 |
| `level [--weeks N] [--out schedule.csv]` | Load table per craft and week, peaks, findings (default 12 weeks) | 1 if PM020 or PM021 |
| `check` | Data findings only | 0 |
| `demo` | Runs `level`, `overdue` and `upcoming --days 14` on the sample plant | 0 |

Input errors (PM001 to PM004) print to stderr and exit 2. Usage errors also exit 2. In `csv` format the findings go to stderr so stdout stays a clean table. Without `--today` the system date is used.

## Input files

All four files are in the folder given by `--data`. Dates are `YYYY-MM-DD`.

- `assets.csv`: `asset_id,name,default_rate_h_per_day` (rate is optional, 0 or more).
- `meters.csv`: `asset_id,date,reading` (cumulative hours).
- `tasks.csv`: `task_id,asset_id,description,craft,est_hours,interval_days,interval_hours,tol_pct,last_done_date,last_done_meter`. Set `interval_days`, `interval_hours`, or both (whichever comes first). `tol_pct` defaults to 10. `last_done_meter` is required with `interval_hours`.
- `capacity.csv`: `week_start,craft,hours`. `week_start` is a Monday. A craft with no row for a week has capacity 0. Duplicate rows add up.

## Rules

Due dates (rules 1 to 5):

1. Calendar: `due = last_done_date + interval_days`, `tol_days = max(1, floor(interval_days x tol_pct / 100 + 0.5))`.
2. Run rate: readings of the last 30 days up to today (2 or more, on different dates): `(last - first) / days between`. Else `default_rate_h_per_day`. Else PM030. A drop in the readings (PM005) ends the series; only readings from the drop onward count.
3. Meter: `due = latest reading date + ceil((last_done_meter + interval_hours - latest reading) / rate)`, `tol_days = max(1, floor(interval_hours x tol_pct / 100 / rate + 0.5))`.
4. Both: the earlier due date wins, a tie uses calendar. Window = `[due - tol_days, due + tol_days]`.
5. Status: `overdue` after the window, `due` inside it, `upcoming` within 30 days, else `planned`.

Leveling (rules 6 to 10): per craft, sort by window end, `est_hours` high to low, `task_id`, occurrence. Choose the ISO week inside the window and the horizon where the load fits the capacity with the lowest fill ratio (ties: nominal week, then the earlier week). If no week fits, take the lowest load and flag PM020. A window before the horizon goes to the first week with PM021. Overdue first occurrences get the window `[today, today]`.

| Code | Severity | Meaning |
|---|---|---|
| PM001 | error | Missing file or column, bad number or date |
| PM002 | error | Duplicate `task_id` or `asset_id`, or unknown `asset_id` |
| PM003 | error | No interval, interval 0 or less, or `interval_hours` without `last_done_meter` |
| PM004 | error | `week_start` is not a Monday |
| PM005 | warning | Meter reading lower than the one before |
| PM010 | warning | Task overdue (one per task) |
| PM020 | warning | Week over capacity after leveling (one per craft and week) |
| PM021 | warning | Occurrence placed outside its window |
| PM030 | warning | No run rate for a meter task |

## Sample output

`go run . level --data samples/plant --today 2026-12-01 --weeks 12` (first craft table, then the end):

```
Craft ELEC
week      before  after  capacity
2026-W49  3.00    8.50   40.00
2026-W50  4.00    8.50   40.00
2026-W51  76.50   64.50  40.00
2026-W52  4.50    4.50   40.00
2026-W53  6.00    6.50   40.00
2027-W01  2.50    4.00   40.00
2027-W02  10.50   6.00   40.00
2027-W03  2.50    7.00   40.00
2027-W04  6.00    6.00   40.00
2027-W05  2.50    2.50   40.00
2027-W06  10.50   6.00   40.00
2027-W07  3.00    7.50   40.00

(LUBE and MECH tables follow in the same form.)

ELEC peak 76.50 -> 64.50 h, peak/avg 6.98 -> 5.89
LUBE peak 32.50 -> 16.50 h, peak/avg 3.42 -> 1.74
MECH peak 45.00 -> 28.00 h, peak/avg 2.88 -> 1.79

Findings (6)
PM005 warning: DEMO-COMP-02: reading 24.8 on 2026-09-23 is lower than 2443.7 on 2026-09-22
PM010 warning: PM-021: overdue, nominal due 2026-11-19, 12 days late
PM010 warning: PM-026: overdue, nominal due 2026-11-11, 20 days late
PM010 warning: PM-039: overdue, nominal due 2026-11-19, 12 days late
PM020 warning: ELEC week 2026-W51: load 64.50 h is over capacity 40.00 h
PM030 warning: PM-020: no run rate for DEMO-FILL-11, meter basis skipped; task left out
```

The exit code is 1 because of the planted PM020: three 20 h `ELEC` tasks have a one-day window in week 2026-W51.

## Design notes

- Dates are a `Day` type (days since 1970-01-01). Date steps are integer adds; `time` is used only to parse, print and get the ISO week.
- Each source file holds one stage: `readers.go` (CSV and PM001 to PM004), `due.go` (rules 1 to 5), `level.go` (occurrences and rules 6 to 10), `report.go` (text, CSV, JSON), `cli.go` (commands and exit codes).
- Same numbers as the original: rounding to 9 decimals before `floor` and `ceil`, Python-style decimal rounding for 2-decimal output, and the compensated float sum that Python 3.12+ uses for the peak-to-average mean.
- The JSON writer is small and hand-made, so the output matches the original byte for byte: sorted keys, 2-space indent, ASCII escapes, floats with at least one decimal.
- `run(args, stdout, stderr)` is the whole program, so the tests call it in process.
- Tests: 4 golden tests (32 command runs against `golden/`, see `golden/README.md`) plus table-driven rule, input, command-line and demo tests.

## Differences from the original

- Not ported: `tools/gen_samples.py` (the sample generator). The sample files are copies of the original files.
- `--today` accepts only `YYYY-MM-DD`. The original also accepts the other ISO 8601 forms that Python `date.fromisoformat` reads.
- Usage errors: the exit code is 2 as in the original, but the message text is not the same as Python `argparse`. Option prefixes (`--wee` for `--weeks`) are not accepted. Single-dash options (`-data`) are accepted, because the Go `flag` package reads them.
- `level --weeks 0` (or less) with occurrences: the original stops with a Python traceback; the port prints empty tables.
- `--out` file that cannot be written: the original stops with a traceback (exit 1); the port prints a message and exits 2.
- CSV parsing uses Go `encoding/csv` with lazy quotes. A file that it cannot parse gives PM001. Numbers accept ASCII digits only (Python also reads other Unicode digits).
- The demo prints `$ go run . <command>` in place of `$ python -m pmlevel <command>`.
- The original has no HTML or SVG output, so nothing of that kind is left out.

## Limits

Out of scope (as in the original): CMMS connection or work order creation; daily or shift-level scheduling; person names, skills matrix or crew assignment; condition-based triggers; interval optimization from failure data; shutdown grouping; parts planning; multi-site; calendar file export; charts; holidays.

The algorithm is greedy. It places one occurrence at a time and never goes back, so the result is not optimal. The tool levels the tasks it is given. It does not prove the schedule is optimal and it does not prevent failures. A human reviews the output before use.

Terms follow EN 13306:2017 (preventive maintenance, scheduled maintenance, overdue). ISO 55000:2024 is context only. Dates and week numbers follow ISO 8601-1:2019.

All data is synthetic.

## License

MIT. See `LICENSE`.
