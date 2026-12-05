package main

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// record is one report row. Values are string, int, float64 or Day.
type record = map[string]any

var (
	dueCols      = []string{"task_id", "asset_id", "basis", "nominal_due", "window_start", "window_end", "status", "est_hours", "craft"}
	overdueCols  = append(slices.Clone(dueCols), "days_late")
	upcomingCols = []string{"task_id", "asset_id", "occurrence", "nominal_due", "window_start", "window_end", "est_hours", "craft"}
	loadCols     = []string{"craft", "week", "before", "after", "capacity"}
	findingCols  = []string{"code", "severity", "message"}
	scheduleCols = []string{"task_id", "occurrence", "nominal_due", "window_start", "window_end",
		"week_nominal", "week_scheduled", "shift_days", "craft", "est_hours", "flag"}
)

func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// cell renders one value for text and CSV: floats with 2 decimals.
func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', 2, 64)
	case int:
		return strconv.Itoa(x)
	case Day:
		return x.String()
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func csvText(cols []string, recs []record) string {
	var b strings.Builder
	writeRow := func(vals []string) {
		for i, v := range vals {
			if i > 0 {
				b.WriteByte(',')
			}
			if strings.ContainsAny(v, ",\"\r\n") {
				v = `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
			}
			b.WriteString(v)
		}
		b.WriteByte('\n')
	}
	writeRow(cols)
	for _, r := range recs {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = cell(r[c])
		}
		writeRow(vals)
	}
	return b.String()
}

// textTable left-aligns the columns with two spaces between them.
func textTable(cols []string, recs []record) string {
	rows := [][]string{cols}
	for _, r := range recs {
		row := make([]string, len(cols))
		for i, c := range cols {
			row[i] = cell(r[c])
		}
		rows = append(rows, row)
	}
	widths := make([]int, len(cols))
	for _, row := range rows {
		for i, v := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(v))
		}
	}
	lines := make([]string, len(rows))
	for n, row := range rows {
		var b strings.Builder
		for i, v := range row {
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(v + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(v)))
		}
		lines[n] = strings.TrimRightFunc(b.String(), unicode.IsSpace)
	}
	return strings.Join(lines, "\n")
}

func findingsText(fs []Finding) string {
	if len(fs) == 0 {
		return "No findings."
	}
	lines := []string{fmt.Sprintf("Findings (%d)", len(fs))}
	for _, f := range fs {
		lines = append(lines, f.Line())
	}
	return strings.Join(lines, "\n")
}

func findingRecords(fs []Finding) []record {
	out := make([]record, len(fs))
	for i, f := range fs {
		out[i] = f.record()
	}
	return out
}

func dueRecords(dues []Due) []record {
	out := make([]record, len(dues))
	for i, d := range dues {
		out[i] = record{"task_id": d.Task.ID, "asset_id": d.Task.AssetID, "basis": d.Basis,
			"nominal_due": d.Nominal, "window_start": d.WindowStart, "window_end": d.WindowEnd,
			"status": d.Status, "est_hours": d.Task.EstHours, "craft": d.Task.Craft}
	}
	return out
}

func upcomingRecords(occs []Occurrence, assetOf map[string]string) []record {
	out := make([]record, len(occs))
	for i, o := range occs {
		out[i] = record{"task_id": o.TaskID, "asset_id": assetOf[o.TaskID], "occurrence": o.N,
			"nominal_due": o.Nominal, "window_start": o.WindowStart, "window_end": o.WindowEnd,
			"est_hours": o.EstHours, "craft": o.Craft}
	}
	return out
}

func loadRecords(r *Result) []record {
	var out []record
	for _, c := range r.Crafts {
		for i, w := range r.Weeks {
			out = append(out, record{"craft": c, "week": w.ISOWeek(), "before": r.Before[c][i],
				"after": r.After[c][i], "capacity": r.Capacity[c][i]})
		}
	}
	return out
}

func peakRecords(r *Result) map[string]any {
	out := map[string]any{}
	for _, c := range r.Crafts {
		pb, pa, rb, ra := r.Stats(c)
		out[c] = record{"peak_before": pb, "peak_after": pa, "ratio_before": rb, "ratio_after": ra}
	}
	return out
}

// scheduleRecords sorts by scheduled week, craft, task and occurrence.
func scheduleRecords(r *Result) []record {
	ps := slices.Clone(r.Placements)
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		wa, wb := a.Scheduled.ISOWeek(), b.Scheduled.ISOWeek()
		switch {
		case wa != wb:
			return wa < wb
		case a.Occ.Craft != b.Occ.Craft:
			return a.Occ.Craft < b.Occ.Craft
		case a.Occ.TaskID != b.Occ.TaskID:
			return a.Occ.TaskID < b.Occ.TaskID
		}
		return a.Occ.N < b.Occ.N
	})
	out := make([]record, len(ps))
	for i, p := range ps {
		o := p.Occ
		out[i] = record{"task_id": o.TaskID, "occurrence": o.N, "nominal_due": o.Nominal,
			"window_start": o.WindowStart, "window_end": o.WindowEnd,
			"week_nominal": p.WeekNominal.ISOWeek(), "week_scheduled": p.Scheduled.ISOWeek(),
			"shift_days": p.ShiftDays, "craft": o.Craft, "est_hours": o.EstHours, "flag": p.Flag}
	}
	return out
}

func levelText(r *Result) string {
	var parts []string
	for _, c := range r.Crafts {
		var rows []record
		for _, rec := range loadRecords(r) {
			if rec["craft"] == c {
				rows = append(rows, rec)
			}
		}
		parts = append(parts, "Craft "+c+"\n"+textTable([]string{"week", "before", "after", "capacity"}, rows))
	}
	var peaks []string
	for _, c := range r.Crafts {
		pb, pa, rb, ra := r.Stats(c)
		peaks = append(peaks, fmt.Sprintf("%s peak %.2f -> %.2f h, peak/avg %.2f -> %.2f", c, pb, pa, rb, ra))
	}
	parts = append(parts, strings.Join(peaks, "\n"), findingsText(r.Findings))
	return strings.Join(parts, "\n\n")
}

// toJSON writes the payload like Python json.dumps(sort_keys=True, indent=2),
// with every float rounded to 2 decimals first.
func toJSON(v any) string {
	var b strings.Builder
	writeJSON(&b, v, "")
	return b.String()
}

func writeJSON(b *strings.Builder, v any, indent string) {
	inner := indent + "  "
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		b.WriteString(jsonString(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case float64:
		b.WriteString(pyFloat(roundTo(x, 2)))
	case Day:
		b.WriteString(jsonString(x.String()))
	case []record:
		items := make([]any, len(x))
		for i, r := range x {
			items[i] = r
		}
		writeJSON(b, items, indent)
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, item := range x {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(inner)
			writeJSON(b, item, inner)
		}
		b.WriteString("\n" + indent + "]")
	case map[string]any:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range sortedKeys(x) {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(inner + jsonString(k) + ": ")
			writeJSON(b, x[k], inner)
		}
		b.WriteString("\n" + indent + "}")
	default:
		b.WriteString(jsonString(fmt.Sprint(x)))
	}
}

// pyFloat formats like Python repr(float) for values that need no exponent.
func pyFloat(x float64) string {
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// jsonString escapes like Python json with ensure_ascii=True.
func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20 || r >= 0x80:
			if r > 0xffff {
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
