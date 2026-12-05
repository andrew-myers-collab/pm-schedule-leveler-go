package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const usage = "usage: pmlevel {due,overdue,upcoming,level,check,demo} --data DIR " +
	"[--today YYYY-MM-DD] [--format text|json|csv] [--days N] [--weeks N] [--out FILE]"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// options holds the parsed command line of one command.
type options struct {
	cmd, data, format, out string
	today                  Day
	days, weeks            int
}

// parseArgs gives the options, or an exit code when parsing stops (0 for help, 2 for errors).
func parseArgs(args []string, stderr io.Writer) (options, int, bool) {
	fail := func(msg string) (options, int, bool) {
		fmt.Fprintln(stderr, usage)
		fmt.Fprintln(stderr, "pmlevel: error: "+msg)
		return options{}, 2, false
	}
	if len(args) == 0 {
		return fail("the following arguments are required: command")
	}
	o := options{cmd: args[0]}
	switch o.cmd {
	case "due", "overdue", "upcoming", "level", "check":
	default:
		return fail(fmt.Sprintf("invalid choice: '%s'", o.cmd))
	}
	fs := flag.NewFlagSet("pmlevel "+o.cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.data, "data", "", "folder with the four CSV files")
	today := fs.String("today", "", "YYYY-MM-DD (default: system date)")
	fs.StringVar(&o.format, "format", "text", "text, json or csv")
	if o.cmd == "upcoming" {
		fs.IntVar(&o.days, "days", 30, "days ahead")
	}
	if o.cmd == "level" {
		fs.IntVar(&o.weeks, "weeks", 12, "horizon in ISO weeks")
		fs.StringVar(&o.out, "out", "", "write the schedule CSV here")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return options{}, 0, false
		}
		return options{}, 2, false
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	switch {
	case fs.NArg() > 0:
		return fail("unrecognized arguments: " + strings.Join(fs.Args(), " "))
	case !set["data"]:
		return fail("the following arguments are required: --data")
	case o.format != "text" && o.format != "json" && o.format != "csv":
		return fail(fmt.Sprintf("argument --format: invalid choice: '%s' (choose from text, json, csv)", o.format))
	}
	o.today = dayOf(time.Now())
	if set["today"] {
		d, err := parseDay(*today)
		if err != nil {
			return fail(fmt.Sprintf("argument --today: bad date '%s', use YYYY-MM-DD", *today))
		}
		o.today = d
	}
	return o, 0, true
}

// run is the whole program. It returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "demo" {
		return demo(stdout, stderr)
	}
	o, code, ok := parseArgs(args, stderr)
	if !ok {
		return code
	}
	data, err := load(o.data)
	if err != nil {
		var ie *InputError
		if errors.As(err, &ie) {
			for _, f := range ie.Findings {
				fmt.Fprintln(stderr, f.Line())
			}
		}
		return 2
	}
	dues, findings := analyze(data, o.today)
	e := emitter{o.format, stdout, stderr}
	switch o.cmd {
	case "due":
		e.emit("tasks", dueCols, dueRecords(dues), findings, "No tasks.")
		return 0
	case "overdue":
		var late []Due
		for _, d := range dues {
			if d.Status == "overdue" {
				late = append(late, d)
			}
		}
		sort.SliceStable(late, func(i, j int) bool {
			if late[i].Nominal != late[j].Nominal {
				return late[i].Nominal < late[j].Nominal
			}
			return late[i].Task.ID < late[j].Task.ID
		})
		recs := dueRecords(late)
		for i, d := range late {
			recs[i]["days_late"] = daysLate(d, o.today)
		}
		e.emit("tasks", overdueCols, recs, findings, "No overdue tasks.")
		if len(late) > 0 {
			return 1
		}
		return 0
	case "upcoming":
		return e.upcoming(dues, findings, o)
	case "check":
		e.emit("findings", findingCols, findingRecords(findings), nil, "No findings.")
		return 0
	}
	return e.level(data, dues, findings, o)
}

type emitter struct {
	format         string
	stdout, stderr io.Writer
}

// emit prints one table plus the findings in the chosen format.
func (e emitter) emit(key string, cols []string, recs []record, findings []Finding, empty string) {
	switch e.format {
	case "json":
		payload := map[string]any{key: recs}
		payload["findings"] = findingRecords(findings) // the check command overwrites its own list here, as the original does
		fmt.Fprintln(e.stdout, toJSON(payload))
	case "csv":
		fmt.Fprint(e.stdout, csvText(cols, recs))
		for _, f := range findings {
			fmt.Fprintln(e.stderr, f.Line())
		}
	default:
		if len(recs) > 0 {
			fmt.Fprintln(e.stdout, textTable(cols, recs))
		} else {
			fmt.Fprintln(e.stdout, empty)
		}
		if len(findings) > 0 || key != "findings" {
			fmt.Fprintln(e.stdout, "\n"+findingsText(findings))
		}
	}
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func (e emitter) upcoming(dues []Due, findings []Finding, o options) int {
	end := o.today + Day(o.days)
	var occs []Occurrence
	for _, oc := range occurrences(dues, o.today, floorDiv(o.days, 7)+2) {
		if o.today <= oc.Nominal && oc.Nominal <= end {
			occs = append(occs, oc)
		}
	}
	sort.SliceStable(occs, func(i, j int) bool {
		a, b := occs[i], occs[j]
		switch {
		case a.Nominal != b.Nominal:
			return a.Nominal < b.Nominal
		case a.TaskID != b.TaskID:
			return a.TaskID < b.TaskID
		}
		return a.N < b.N
	})
	assetOf := map[string]string{}
	for _, d := range dues {
		assetOf[d.Task.ID] = d.Task.AssetID
	}
	e.emit("occurrences", upcomingCols, upcomingRecords(occs, assetOf), findings, "No upcoming occurrences.")
	return 0
}

func (e emitter) level(data *Data, dues []Due, findings []Finding, o options) int {
	r := level(occurrences(dues, o.today, o.weeks), data.Capacity, o.today, o.weeks)
	all := append(append([]Finding(nil), findings...), r.Findings...)
	sortFindings(all)
	r.Findings = all
	schedule := scheduleRecords(r)
	if o.out != "" {
		if err := os.WriteFile(o.out, []byte(csvText(scheduleCols, schedule)), 0o644); err != nil {
			fmt.Fprintln(e.stderr, "pmlevel: cannot write --out file:", err)
			return 2
		}
	}
	switch e.format {
	case "json":
		fmt.Fprintln(e.stdout, toJSON(map[string]any{
			"findings": findingRecords(all), "load": loadRecords(r), "peaks": peakRecords(r),
			"schedule": schedule, "today": o.today, "weeks": o.weeks}))
	case "csv":
		fmt.Fprint(e.stdout, csvText(loadCols, loadRecords(r)))
		for _, f := range all {
			fmt.Fprintln(e.stderr, f.Line())
		}
	default:
		fmt.Fprintln(e.stdout, levelText(r))
	}
	for _, f := range all {
		if f.Code == "PM020" || f.Code == "PM021" {
			return 1
		}
	}
	return 0
}

// demo runs three commands on the sample plant with a fixed date. It always exits 0.
func demo(stdout, stderr io.Writer) int {
	data := []string{"--data", "samples/plant", "--today", "2026-12-01"}
	for _, cmd := range [][]string{{"level", "--weeks", "12"}, {"overdue"}, {"upcoming", "--days", "14"}} {
		args := append(append([]string(nil), cmd...), data...)
		fmt.Fprintf(stdout, "$ go run . %s\n\n", strings.Join(args, " "))
		code := run(args, stdout, stderr)
		fmt.Fprintf(stdout, "\n(exit %d)\n\n", code)
	}
	return 0
}
