package main

import (
	"fmt"
	"sort"
)

const eps = 1e-9

// Occurrence is one repeat of a task inside the horizon.
type Occurrence struct {
	TaskID      string
	N           int
	Nominal     Day
	WindowStart Day
	WindowEnd   Day
	Craft       string
	EstHours    float64
}

// horizon gives the first Monday and the last Sunday of n weeks from the week of today.
func horizon(today Day, weeks int) (Day, Day) {
	start := today.Monday()
	return start, start + Day(7*weeks-1)
}

// occurrences repeats each due by its step up to the horizon end.
// An overdue first occurrence gets the window [today, today].
func occurrences(dues []Due, today Day, weeks int) []Occurrence {
	_, end := horizon(today, weeks)
	var out []Occurrence
	for _, d := range dues {
		for k, nominal := 1, d.Nominal; nominal <= end; k, nominal = k+1, nominal+Day(d.StepDays) {
			ws, we := nominal-Day(d.TolDays), nominal+Day(d.TolDays)
			if k == 1 && d.Status == "overdue" {
				ws, we = today, today
			}
			out = append(out, Occurrence{d.Task.ID, k, nominal, ws, we, d.Task.Craft, d.Task.EstHours})
		}
	}
	return out
}

// Placement is where leveling put one occurrence.
type Placement struct {
	Occ         Occurrence
	WeekNominal Day // Monday of the week used for the "before" load
	WeekChosen  Day
	Scheduled   Day
	ShiftDays   int
	Flag        string // "", "PM020" or "PM021"
}

// Result is the leveled schedule with loads per craft and week.
type Result struct {
	Weeks      []Day
	Crafts     []string
	Placements []Placement
	Before     map[string][]float64
	After      map[string][]float64
	Capacity   map[string][]float64
	Findings   []Finding
}

// Stats gives the peak before and after and the peak-to-average ratios (rule 10).
func (r *Result) Stats(craft string) (peakBefore, peakAfter, ratioBefore, ratioAfter float64) {
	one := func(loads []float64) (float64, float64) {
		if len(loads) == 0 {
			return 0, 0
		}
		peak := loads[0]
		for _, v := range loads[1:] {
			peak = max(peak, v)
		}
		if mean := pySum(loads) / float64(len(loads)); mean > 0 {
			return peak, roundTo(peak/mean, 2)
		}
		return peak, 0
	}
	peakBefore, ratioBefore = one(r.Before[craft])
	peakAfter, ratioAfter = one(r.After[craft])
	return
}

type craftWeek struct {
	Craft string
	Week  Day
}

// candidates are the Mondays that touch the window and lie inside the horizon (rule 7).
func candidates(o Occurrence, hs, he Day) []Day {
	var out []Day
	for w := o.WindowStart.Monday(); w <= o.WindowEnd; w += 7 {
		if hs <= w && w <= he.Monday() {
			out = append(out, w)
		}
	}
	return out
}

// level places each occurrence greedily per craft (rules 6 to 9).
func level(occs []Occurrence, capacity map[capKey]float64, today Day, nWeeks int) *Result {
	hs, he := horizon(today, nWeeks)
	weeks := make([]Day, 0, max(nWeeks, 0))
	for i := 0; i < nWeeks; i++ {
		weeks = append(weeks, hs+Day(7*i))
	}
	craftSet := map[string]bool{}
	for _, o := range occs {
		craftSet[o.Craft] = true
	}
	crafts := sortedKeys(craftSet)
	capOf := func(c string, w Day) float64 { return capacity[capKey{w, c}] }

	order := append([]Occurrence(nil), occs...)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		switch {
		case a.Craft != b.Craft:
			return a.Craft < b.Craft
		case a.WindowEnd != b.WindowEnd:
			return a.WindowEnd < b.WindowEnd
		case a.EstHours != b.EstHours:
			return a.EstHours > b.EstHours
		case a.TaskID != b.TaskID:
			return a.TaskID < b.TaskID
		}
		return a.N < b.N
	})

	load, before := map[craftWeek]float64{}, map[craftWeek]float64{}
	var placements []Placement
	var findings []Finding
	for _, o := range order {
		c := o.Craft
		weekNom := minDay(maxDay(o.Nominal, hs), he).Monday()
		before[craftWeek{c, weekNom}] += o.EstHours
		cands := candidates(o, hs, he)
		var chosen Day
		flag := ""
		if len(cands) == 0 {
			flag = "PM021"
			chosen = he.Monday()
			if o.WindowEnd < hs {
				chosen = hs
			}
		} else {
			chosen, flag = pickWeek(cands, weekNom, o.EstHours, func(w Day) float64 { return load[craftWeek{c, w}] },
				func(w Day) float64 { return capOf(c, w) })
		}
		load[craftWeek{c, chosen}] += o.EstHours
		sched := minDay(maxDay(chosen, o.WindowStart), o.WindowEnd)
		if flag == "PM021" {
			sched = chosen
			findings = append(findings, Finding{"PM021", "warning", fmt.Sprintf(
				"%s occurrence %d: window %s..%s is outside the horizon, placed in %s",
				o.TaskID, o.N, o.WindowStart, o.WindowEnd, chosen.ISOWeek())})
		}
		placements = append(placements, Placement{o, weekNom, chosen, sched, int(sched - o.Nominal), flag})
	}

	r := &Result{weeks, crafts, placements, map[string][]float64{}, map[string][]float64{},
		map[string][]float64{}, findings}
	for _, c := range crafts {
		for _, w := range weeks {
			k := craftWeek{c, w}
			if load[k] > capOf(c, w)+eps {
				r.Findings = append(r.Findings, Finding{"PM020", "warning", fmt.Sprintf(
					"%s week %s: load %.2f h is over capacity %.2f h", c, w.ISOWeek(), load[k], capOf(c, w))})
			}
			r.Before[c] = append(r.Before[c], before[k])
			r.After[c] = append(r.After[c], load[k])
			r.Capacity[c] = append(r.Capacity[c], capOf(c, w))
		}
	}
	return r
}

// pickWeek chooses the fitting week with the lowest fill ratio; ties go to the nominal
// week, then to the earlier week. With no fit it takes the lowest load and flags PM020.
func pickWeek(cands []Day, weekNom Day, est float64, loadOf, capOf func(Day) float64) (Day, string) {
	best, found := Day(0), false
	var bestRatio float64
	for _, w := range cands {
		cp := capOf(w)
		if cp <= 0 || loadOf(w)+est > cp+eps {
			continue
		}
		ratio := roundTo((loadOf(w)+est)/cp, 9)
		better := !found || ratio < bestRatio ||
			(ratio == bestRatio && w == weekNom && best != weekNom)
		if better {
			best, bestRatio, found = w, ratio, true
		}
	}
	if found {
		return best, ""
	}
	best = cands[0]
	for _, w := range cands[1:] {
		if roundTo(loadOf(w), 9) < roundTo(loadOf(best), 9) {
			best = w
		}
	}
	return best, "PM020"
}
