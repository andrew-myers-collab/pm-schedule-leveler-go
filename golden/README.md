# Golden files

The original Python tool `pm-schedule-leveler` made every file in this folder. It ran on the build machine
(Python 3.14) with the command `python -m pmlevel <arguments> --data golden/<case>/input`. No value here
was typed by hand.

`cases.txt` has one line per run: `case name exit-code arguments...`. The word `OUT` stands for the
`--out` file. The test writes that file to a temporary folder.

For each run:

- `<name>.out` is standard output.
- `<name>.err` is standard error. No file means empty.
- `<name>.schedule.csv` is the `--out` file (only for runs with `OUT`).

Cases:

| Case | Kind | Content |
|---|---|---|
| `plant` | planted defects | The sample plant of the original (`samples/plant`), today 2026-12-01: PM005, three PM010, PM020, PM030 |
| `clean` | clean | The two-task worked example of the original README, today 2026-12-01: no findings, exit 0 |
| `edge` | edge | Today 2026-12-28 (ISO week 2026-W53): meter reset, reading after today, default rate, rate 0, both basis, PM021 for old weekly occurrences, weeks with no capacity, duplicate capacity rows, a quoted description with a comma |
| `badinput` | input errors | PM001 to PM004 in all four files: exit 2, errors on standard error |

The tests compare the text of the port with these files after CRLF is changed to LF.
All data is synthetic.
