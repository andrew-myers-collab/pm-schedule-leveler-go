package main

import (
	"fmt"
	"sort"
	"strconv"
)

const (
	rateDays     = 30 // readings window for the run rate
	upcomingDays = 30 // status "upcoming" reach
)

// runRate is the meter rate of one asset and its latest reading after the last reset.
type runRate struct {
	rate      float64 // hours per day, 0 = no rate
	hasLatest bool
	latestDay Day
	latestVal float64
}

// Due is the next due date of one task (rules 1 to 5).
type Due struct {
	Task        Task
	Basis       string
	Nominal     Day
	TolDays     int
	WindowStart Day
	WindowEnd   Day
	Status      string
	StepDays    int
}

// pyG formats like Python "{:g}".
func pyG(x float64) string { return strconv.FormatFloat(x, 'g', 6, 64) }

// assetRates applies rule 2 and gives the PM005 findings.
func assetRates(d *Data, today Day) (map[string]runRate, []Finding) {
	byAsset := map[string][]Reading{}
	for _, r := range d.Readings {
		if r.Day <= today {
			byAsset[r.AssetID] = append(byAsset[r.AssetID], r)
		}
	}
	var findings []Finding
	out := map[string]runRate{}
	for _, id := range d.Order {
		series := byAsset[id]
		sort.SliceStable(series, func(i, j int) bool { return series[i].Day < series[j].Day })
		start := 0
		for i := 1; i < len(series); i++ {
			if series[i].Value < series[i-1].Value {
				findings = append(findings, Finding{"PM005", "warning", fmt.Sprintf(
					"%s: reading %s on %s is lower than %s on %s", id,
					pyG(series[i].Value), series[i].Day, pyG(series[i-1].Value), series[i-1].Day)})
				start = i
			}
		}
		series = series[start:]
		var rr runRate
		if n := len(series); n > 0 {
			rr.hasLatest, rr.latestDay, rr.latestVal = true, series[n-1].Day, series[n-1].Value
		}
		var recent []Reading
		for _, r := range series {
			if int(today-r.Day) <= rateDays {
				recent = append(recent, r)
			}
		}
		if n := len(recent); n >= 2 && recent[n-1].Day != recent[0].Day {
			span := float64(recent[n-1].Day - recent[0].Day)
			if v := (recent[n-1].Value - recent[0].Value) / span; v > 0 {
				rr.rate = v
			}
		}
		if rr.rate == 0 && d.Assets[id].DefaultRate > 0 {
			rr.rate = d.Assets[id].DefaultRate
		}
		out[id] = rr
	}
	return out, findings
}

func statusOf(today, windowStart, windowEnd, nominal Day) string {
	switch {
	case today > windowEnd:
		return "overdue"
	case windowStart <= today:
		return "due"
	case nominal <= today+upcomingDays:
		return "upcoming"
	}
	return "planned"
}

// basisDue is one candidate due date with its tolerance and repeat step.
type basisDue struct {
	due       Day
	tol, step int
}

// computeDue applies rules 1, 3 and 4 to one task. ok is false when the task is left out.
func computeDue(t Task, rr runRate, today Day) (Due, bool, []Finding) {
	var findings []Finding
	var cal, met *basisDue
	if t.IntervalDays > 0 {
		tol := max(1, halfUp(float64(t.IntervalDays)*t.TolPct/100))
		cal = &basisDue{t.LastDone + Day(t.IntervalDays), tol, t.IntervalDays}
	}
	if t.IntervalHours > 0 {
		if rr.rate > 0 {
			day, reading := t.LastDone, t.LastMeter
			if rr.hasLatest {
				day, reading = rr.latestDay, rr.latestVal
			}
			remaining := t.LastMeter + t.IntervalHours - reading
			met = &basisDue{
				due:  day + Day(ceilDays(remaining/rr.rate)),
				tol:  max(1, halfUp(t.IntervalHours*t.TolPct/100/rr.rate)),
				step: max(1, ceilDays(t.IntervalHours/rr.rate)),
			}
		} else {
			leftOut := ""
			if cal == nil {
				leftOut = "; task left out"
			}
			findings = append(findings, Finding{"PM030", "warning", fmt.Sprintf(
				"%s: no run rate for %s, meter basis skipped%s", t.ID, t.AssetID, leftOut)})
		}
	}
	var basis string
	var pick *basisDue
	switch {
	case cal != nil && met != nil && met.due < cal.due:
		basis, pick = "both:meter", met
	case cal != nil && met != nil:
		basis, pick = "both:calendar", cal
	case cal != nil:
		basis, pick = "calendar", cal // also when the meter basis was skipped
	case met != nil:
		basis, pick = "meter", met
	default:
		return Due{}, false, findings
	}
	ws, we := pick.due-Day(pick.tol), pick.due+Day(pick.tol)
	return Due{t, basis, pick.due, pick.tol, ws, we, statusOf(today, ws, we, pick.due), pick.step}, true, findings
}

// analyze gives the dues sorted by task_id and all findings sorted by code and message.
func analyze(d *Data, today Day) ([]Due, []Finding) {
	rates, findings := assetRates(d, today)
	tasks := append([]Task(nil), d.Tasks...)
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	var dues []Due
	for _, t := range tasks {
		due, ok, found := computeDue(t, rates[t.AssetID], today)
		findings = append(findings, found...)
		if !ok {
			continue
		}
		dues = append(dues, due)
		if due.Status == "overdue" {
			findings = append(findings, Finding{"PM010", "warning", fmt.Sprintf(
				"%s: overdue, nominal due %s, %d days late", t.ID, due.Nominal, daysLate(due, today))})
		}
	}
	sortFindings(findings)
	return dues, findings
}

func daysLate(d Due, today Day) int { return int(today - d.Nominal) }

func sortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Code != fs[j].Code {
			return fs[i].Code < fs[j].Code
		}
		return fs[i].Message < fs[j].Message
	})
}
