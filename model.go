package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

// Day is a calendar date as a count of days since 1970-01-01.
type Day int

const isoLayout = "2006-01-02"

var errBadDate = errors.New("bad date")

// parseDay accepts only YYYY-MM-DD with a real calendar date.
func parseDay(s string) (Day, error) {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return 0, errBadDate
	}
	for i, c := range s {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return 0, errBadDate
		}
	}
	t, err := time.Parse(isoLayout, s)
	if err != nil || t.Year() < 1 {
		return 0, errBadDate
	}
	return Day(t.Unix() / 86400), nil
}

func dayOf(t time.Time) Day {
	return Day(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

func (d Day) time() time.Time { return time.Unix(int64(d)*86400, 0).UTC() }

func (d Day) String() string { return d.time().Format(isoLayout) }

// Monday gives the Monday of the ISO week of d.
func (d Day) Monday() Day { return d - Day((int(d.time().Weekday())+6)%7) }

// ISOWeek gives the label YYYY-Www.
func (d Day) ISOWeek() string {
	y, w := d.time().ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

func minDay(a, b Day) Day {
	if a < b {
		return a
	}
	return b
}

func maxDay(a, b Day) Day {
	if a > b {
		return a
	}
	return b
}

// Finding is one rule result. Errors are PM001 to PM004, the rest are warnings.
type Finding struct {
	Code, Severity, Message string
}

func (f Finding) Line() string { return f.Code + " " + f.Severity + ": " + f.Message }

func (f Finding) record() record {
	return record{"code": f.Code, "severity": f.Severity, "message": f.Message}
}

type Asset struct {
	ID, Name    string
	DefaultRate float64 // hours per day, 0 = not set
}

type Reading struct {
	AssetID string
	Day     Day
	Value   float64
}

// Task is one PM task. A zero interval means "not set"; the reader rejects values <= 0.
type Task struct {
	ID, AssetID, Description, Craft string
	EstHours                        float64
	IntervalDays                    int
	IntervalHours                   float64
	TolPct                          float64
	LastDone                        Day
	LastMeter                       float64
}

type capKey struct {
	Week  Day
	Craft string
}

// Data holds the four input files after the checks.
type Data struct {
	Assets   map[string]Asset
	Order    []string // asset IDs in file order
	Readings []Reading
	Tasks    []Task
	Capacity map[capKey]float64
}

// roundTo rounds to n decimals the way Python round() does (correct decimal rounding).
func roundTo(x float64, n int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return v
}

// halfUp rounds half away from zero for positive values, after a 9-decimal guard.
func halfUp(x float64) int { return int(math.Floor(roundTo(x, 9) + 0.5)) }

func ceilDays(x float64) int { return int(math.Ceil(roundTo(x, 9))) }

// pySum adds floats with the Neumaier compensation that Python 3.12+ sum() uses.
func pySum(xs []float64) float64 {
	var s, c float64
	for _, x := range xs {
		t := s + x
		if math.Abs(s) >= math.Abs(x) {
			c += (s - t) + x
		} else {
			c += (x - t) + s
		}
		s = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		s += c
	}
	return s
}
