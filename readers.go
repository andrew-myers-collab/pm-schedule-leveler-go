package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	assetCols = []string{"asset_id", "name", "default_rate_h_per_day"}
	meterCols = []string{"asset_id", "date", "reading"}
	taskCols  = []string{"task_id", "asset_id", "description", "craft", "est_hours", "interval_days",
		"interval_hours", "tol_pct", "last_done_date", "last_done_meter"}
	capCols = []string{"week_start", "craft", "hours"}
)

// InputError carries every PM001 to PM004 finding of one load.
type InputError struct{ Findings []Finding }

func (e *InputError) Error() string {
	lines := make([]string, len(e.Findings))
	for i, f := range e.Findings {
		lines[i] = f.Line()
	}
	return strings.Join(lines, "; ")
}

// checker collects input errors while the files are read.
type checker struct{ errs []Finding }

func (c *checker) add(code, format string, a ...any) {
	c.errs = append(c.errs, Finding{code, "error", fmt.Sprintf(format, a...)})
}

type csvRow struct {
	line   int
	fields map[string]string
}

// rows reads one CSV file into maps keyed by header. It gives nil after a PM001 error.
func (c *checker) rows(dir, name string, cols []string) []csvRow {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		c.add("PM001", "%s: file not found", name)
		return nil
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		c.add("PM001", "%s: %v", name, err)
		return nil
	}
	var header []string
	if len(records) > 0 {
		header = records[0]
	}
	var missing []string
	for _, col := range cols {
		found := false
		for _, h := range header {
			found = found || h == col
		}
		if !found {
			missing = append(missing, col)
		}
	}
	if len(missing) > 0 {
		c.add("PM001", "%s: missing column %s", name, strings.Join(missing, ", "))
		return nil
	}
	out := make([]csvRow, 0, len(records))
	for i, rec := range records[1:] {
		m := map[string]string{}
		for j, h := range header {
			if j < len(rec) {
				m[h] = rec[j]
			} else {
				m[h] = ""
			}
		}
		out = append(out, csvRow{i + 2, m})
	}
	return out
}

func (c *checker) date(value, where string) (Day, bool) {
	value = strings.TrimSpace(value)
	d, err := parseDay(value)
	if err != nil {
		c.add("PM001", "%s: bad date '%s'", where, value)
		return 0, false
	}
	return d, true
}

// parsePyFloat accepts what Python float() accepts for plain decimal text.
func parsePyFloat(s string) (float64, error) {
	if strings.ContainsAny(s, "xX") { // Go reads hex floats, Python does not

		return 0, errors.New("not a number")
	}
	if strings.Contains(s, "_") {
		for i := 0; i < len(s); i++ {
			if s[i] == '_' && (i == 0 || i == len(s)-1 || !isDigit(s[i-1]) || !isDigit(s[i+1])) {
				return 0, errors.New("not a number")
			}
		}
		s = strings.ReplaceAll(s, "_", "")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, err
	}
	return v, nil
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

type numKind int

const (
	nonNeg   numKind = iota // >= 0
	positive                // > 0
	anyNum
)

// num parses a number. ok is false when the cell is empty or bad.
func (c *checker) num(value, where string, optional bool, kind numKind) (float64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		if !optional {
			c.add("PM001", "%s: value is empty", where)
		}
		return 0, false
	}
	n, err := parsePyFloat(value)
	bad := err != nil || math.IsNaN(n) || math.IsInf(n, 0) ||
		(kind == nonNeg && n < 0) || (kind == positive && n <= 0)
	if bad {
		c.add("PM001", "%s: bad number '%s'", where, value)
		return 0, false
	}
	return n, true
}

func (c *checker) whole(value, where string) (int, bool) {
	n, ok := c.num(value, where, true, anyNum)
	if ok && n != math.Trunc(n) {
		c.add("PM001", "%s: days must be a whole number", where)
		return 0, false
	}
	return int(n), ok
}

func (c *checker) readAssets(dir string) (map[string]Asset, []string) {
	assets, order := map[string]Asset{}, []string{}
	for _, row := range c.rows(dir, "assets.csv", assetCols) {
		where := fmt.Sprintf("assets.csv line %d", row.line)
		id := strings.TrimSpace(row.fields["asset_id"])
		if id == "" {
			c.add("PM001", "%s: asset_id is empty", where)
			continue
		}
		rate, _ := c.num(row.fields["default_rate_h_per_day"], where, true, nonNeg)
		if _, dup := assets[id]; dup {
			c.add("PM002", "%s: duplicate asset_id %s", where, id)
			continue
		}
		assets[id] = Asset{id, strings.TrimSpace(row.fields["name"]), rate}
		order = append(order, id)
	}
	return assets, order
}

func (c *checker) readMeters(dir string) []Reading {
	var out []Reading
	for _, row := range c.rows(dir, "meters.csv", meterCols) {
		where := fmt.Sprintf("meters.csv line %d", row.line)
		day, okDay := c.date(row.fields["date"], where)
		value, okVal := c.num(row.fields["reading"], where, false, nonNeg)
		if okDay && okVal {
			out = append(out, Reading{strings.TrimSpace(row.fields["asset_id"]), day, value})
		}
	}
	return out
}

func (c *checker) readTasks(dir string) []Task {
	var out []Task
	for _, row := range c.rows(dir, "tasks.csv", taskCols) {
		f := row.fields
		where := fmt.Sprintf("tasks.csv line %d", row.line)
		before := len(c.errs)
		id := strings.TrimSpace(f["task_id"])
		if id == "" {
			c.add("PM001", "%s: task_id is empty", where)
		}
		est, _ := c.num(f["est_hours"], where+" est_hours", false, positive)
		days, hasDays := c.whole(f["interval_days"], where+" interval_days")
		hours, hasHours := c.num(f["interval_hours"], where+" interval_hours", true, anyNum)
		tol, hasTol := c.num(f["tol_pct"], where+" tol_pct", true, nonNeg)
		done, _ := c.date(f["last_done_date"], where+" last_done_date")
		meter, hasMeter := c.num(f["last_done_meter"], where+" last_done_meter", true, nonNeg)
		if len(c.errs) > before {
			continue
		}
		switch {
		case !hasDays && !hasHours:
			c.add("PM003", "%s: %s has no interval", where, id)
		case (hasDays && days <= 0) || (hasHours && hours <= 0):
			c.add("PM003", "%s: %s has an interval <= 0", where, id)
		case hasHours && !hasMeter:
			c.add("PM003", "%s: %s has interval_hours but no last_done_meter", where, id)
		default:
			if !hasTol {
				tol = 10
			}
			out = append(out, Task{id, strings.TrimSpace(f["asset_id"]), strings.TrimSpace(f["description"]),
				strings.TrimSpace(f["craft"]), est, days, hours, tol, done, meter})
		}
	}
	return out
}

func (c *checker) readCapacity(dir string) map[capKey]float64 {
	out := map[capKey]float64{}
	for _, row := range c.rows(dir, "capacity.csv", capCols) {
		where := fmt.Sprintf("capacity.csv line %d", row.line)
		week, okWeek := c.date(row.fields["week_start"], where)
		hours, okHours := c.num(row.fields["hours"], where, false, nonNeg)
		if !okWeek || !okHours {
			continue
		}
		if week != week.Monday() {
			c.add("PM004", "%s: week_start %s is not a Monday", where, week)
			continue
		}
		out[capKey{week, strings.TrimSpace(row.fields["craft"])}] += hours
	}
	return out
}

// load reads the four files in dir. It returns *InputError with every error found.
func load(dir string) (*Data, error) {
	c := &checker{}
	assets, order := c.readAssets(dir)
	readings := c.readMeters(dir)
	tasks := c.readTasks(dir)
	capacity := c.readCapacity(dir)
	seen := map[string]bool{}
	for _, t := range tasks {
		if seen[t.ID] {
			c.add("PM002", "duplicate task_id %s", t.ID)
		}
		seen[t.ID] = true
		if _, ok := assets[t.AssetID]; !ok {
			c.add("PM002", "task %s: unknown asset_id %s", t.ID, t.AssetID)
		}
	}
	unknown := map[string]bool{}
	for _, r := range readings {
		if _, ok := assets[r.AssetID]; !ok {
			unknown[r.AssetID] = true
		}
	}
	for _, id := range sortedKeys(unknown) {
		c.add("PM002", "meters.csv: unknown asset_id %s", id)
	}
	if len(c.errs) > 0 {
		return nil, &InputError{c.errs}
	}
	return &Data{assets, order, readings, tasks, capacity}, nil
}
