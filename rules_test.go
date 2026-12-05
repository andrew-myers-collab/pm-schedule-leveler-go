package main

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fixture is a small data folder. Empty slices keep the header only.
type fixture struct {
	assets, meters, tasks, capacity []string
	skip                            []string
}

var headers = map[string]string{
	"assets.csv":   "asset_id,name,default_rate_h_per_day",
	"meters.csv":   "asset_id,date,reading",
	"tasks.csv":    "task_id,asset_id,description,craft,est_hours,interval_days,interval_hours,tol_pct,last_done_date,last_done_meter",
	"capacity.csv": "week_start,craft,hours",
}

func defaultCapacity() []string {
	var out []string
	for i := 0; i < 16; i++ {
		out = append(out, (mustDay("2026-11-30")+Day(7*i)).String()+",MECH,40")
	}
	return out
}

func baseFixture() fixture {
	return fixture{
		assets: []string{"DEMO-PUMP-01,Demo pump,", "DEMO-COMP-02,Demo compressor,"},
		meters: []string{"DEMO-COMP-02,2026-11-21,1440", "DEMO-COMP-02,2026-12-01,1600"},
		tasks: []string{
			"PM-001,DEMO-PUMP-01,Lubricate bearings,MECH,1.5,30,,10,2026-11-01,",
			"PM-002,DEMO-COMP-02,Change oil filter,MECH,2.0,,500,10,2026-10-20,1200",
		},
		capacity: defaultCapacity(),
	}
}

func (f fixture) write(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]string{"assets.csv": f.assets, "meters.csv": f.meters,
		"tasks.csv": f.tasks, "capacity.csv": f.capacity}
	for name, rows := range files {
		if contains(f.skip, name) {
			continue
		}
		text := strings.Join(append([]string{headers[name]}, rows...), "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func mustDay(s string) Day {
	d, err := parseDay(s)
	if err != nil {
		panic(err)
	}
	return d
}

var today = mustDay("2026-12-01")

func task(id, asset, days, hours, done, meter, tol string) string {
	return strings.Join([]string{id, asset, "x", "MECH", "1", days, hours, tol, done, meter}, ",")
}

func mustLoad(t *testing.T, dir string) *Data {
	t.Helper()
	d, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func duesOf(t *testing.T, f fixture) (map[string]Due, []Finding) {
	t.Helper()
	dues, findings := analyze(mustLoad(t, f.write(t)), today)
	m := map[string]Due{}
	for _, d := range dues {
		m[d.Task.ID] = d
	}
	return m, findings
}

func codes(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Code)
	}
	return out
}

// loadErrors gives the sorted distinct codes of an InputError.
func loadErrors(t *testing.T, f fixture) ([]string, []Finding) {
	t.Helper()
	_, err := load(f.write(t))
	var ie *InputError
	if !errors.As(err, &ie) {
		t.Fatalf("want InputError, got %v", err)
	}
	set := map[string]bool{}
	for _, x := range ie.Findings {
		set[x.Code] = true
	}
	return sortedKeys(set), ie.Findings
}

func runCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

// --- Input rules PM001 to PM004 ---

func TestInputRules(t *testing.T) {
	f := baseFixture
	cases := []struct {
		name string
		fix  fixture
		want []string
		n    int // number of findings, 0 = do not check
		text string
	}{
		{"PM001 bad date", func() fixture { x := f(); x.meters = []string{"DEMO-COMP-02,2026-13-45,1440"}; return x }(), []string{"PM001"}, 1, "bad date '2026-13-45'"},
		{"PM001 missing file", func() fixture { x := f(); x.skip = []string{"capacity.csv"}; return x }(), []string{"PM001"}, 1, "capacity.csv: file not found"},
		{"PM001 missing column", func() fixture { x := f(); x.skip = []string{"meters.csv"}; return x }(), []string{"PM001"}, 1, "meters.csv"},
		{"PM001 bad number", func() fixture {
			x := f()
			x.tasks = []string{task("PM-1", "DEMO-PUMP-01", "30", "", "2026-11-01", "", "abc")}
			return x
		}(), []string{"PM001"}, 1, "tol_pct: bad number 'abc'"},
		{"PM001 days not whole", func() fixture {
			x := f()
			x.tasks = []string{task("PM-1", "DEMO-PUMP-01", "7.5", "", "2026-11-01", "", "10")}
			return x
		}(), []string{"PM001"}, 1, "days must be a whole number"},
		{"PM002 unknown asset", func() fixture {
			x := f()
			x.tasks = []string{"PM-009,DEMO-NONE-99,x,MECH,1,30,,10,2026-11-01,"}
			return x
		}(), []string{"PM002"}, 1, "unknown asset_id DEMO-NONE-99"},
		{"PM002 duplicate task", func() fixture { x := f(); x.tasks = []string{x.tasks[0], x.tasks[0]}; return x }(), []string{"PM002"}, 1, "duplicate task_id PM-001"},
		{"PM002 duplicate asset", func() fixture { x := f(); x.assets = append(x.assets, "DEMO-PUMP-01,Copy,"); return x }(), []string{"PM002"}, 1, "duplicate asset_id DEMO-PUMP-01"},
		{"PM003 cases", func() fixture {
			x := f()
			x.tasks = []string{
				"PM-010,DEMO-PUMP-01,x,MECH,1,,,10,2026-11-01,",
				"PM-011,DEMO-PUMP-01,x,MECH,1,0,,10,2026-11-01,",
				"PM-012,DEMO-PUMP-01,x,MECH,1,,-5,10,2026-11-01,3",
				"PM-013,DEMO-PUMP-01,x,MECH,1,,500,10,2026-11-01,",
			}
			return x
		}(), []string{"PM003"}, 4, "PM-013 has interval_hours but no last_done_meter"},
		{"PM004 not Monday", func() fixture { x := f(); x.capacity = []string{"2026-12-02,MECH,40"}; return x }(), []string{"PM004"}, 1, "week_start 2026-12-02 is not a Monday"},
	}
	// A missing column needs a file with a wrong header.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.fix.write(t)
			if tc.name == "PM001 missing column" {
				os.WriteFile(filepath.Join(dir, "meters.csv"), []byte("asset_id,date\n"), 0o644)
			}
			_, err := load(dir)
			var ie *InputError
			if !errors.As(err, &ie) {
				t.Fatalf("want InputError, got %v", err)
			}
			set := map[string]bool{}
			joined := ""
			for _, x := range ie.Findings {
				set[x.Code] = true
				joined += x.Line() + "\n"
			}
			if got := sortedKeys(set); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("codes %v, want %v", got, tc.want)
			}
			if tc.n > 0 && len(ie.Findings) != tc.n {
				t.Errorf("%d findings, want %d:\n%s", len(ie.Findings), tc.n, joined)
			}
			if !strings.Contains(joined, tc.text) {
				t.Errorf("findings %q do not contain %q", joined, tc.text)
			}
		})
	}
}

func TestCleanFixtureLoads(t *testing.T) {
	d := mustLoad(t, baseFixture().write(t))
	if len(d.Assets) != 2 || len(d.Tasks) != 2 || len(d.Readings) != 2 || len(d.Capacity) != 16 {
		t.Errorf("counts %d %d %d %d", len(d.Assets), len(d.Tasks), len(d.Readings), len(d.Capacity))
	}
	if d.Tasks[0].TolPct != 10 {
		t.Errorf("tol_pct %v", d.Tasks[0].TolPct)
	}
}

func TestDuplicateCapacityRowsAddUp(t *testing.T) {
	x := baseFixture()
	x.capacity = []string{"2026-11-30,MECH,10", "2026-11-30,MECH,5.5"}
	d := mustLoad(t, x.write(t))
	if got := d.Capacity[capKey{mustDay("2026-11-30"), "MECH"}]; got != 15.5 {
		t.Errorf("capacity %v, want 15.5", got)
	}
}

func TestSampleData(t *testing.T) {
	d := mustLoad(t, filepath.Join("samples", "plant"))
	if len(d.Assets) != 12 || len(d.Tasks) != 40 || len(d.Readings) != 990 || len(d.Capacity) != 48 {
		t.Errorf("counts %d %d %d %d", len(d.Assets), len(d.Tasks), len(d.Readings), len(d.Capacity))
	}
}

// --- Due date rules 1 to 5 ---

func TestWorkedExample(t *testing.T) {
	dues, findings := duesOf(t, baseFixture())
	a, b := dues["PM-001"], dues["PM-002"]
	if a.Nominal != mustDay("2026-12-01") || a.TolDays != 3 || a.Status != "due" || a.Basis != "calendar" ||
		a.WindowStart != mustDay("2026-11-28") || a.WindowEnd != mustDay("2026-12-04") {
		t.Errorf("PM-001 %+v", a)
	}
	if b.Nominal != mustDay("2026-12-08") || b.TolDays != 3 || b.Basis != "meter" ||
		b.WindowStart != mustDay("2026-12-05") || b.WindowEnd != mustDay("2026-12-11") || b.StepDays != 32 {
		t.Errorf("PM-002 %+v", b)
	}
	if len(findings) != 0 {
		t.Errorf("findings %v", findings)
	}
}

func TestToleranceMinimumOneDay(t *testing.T) {
	x := baseFixture()
	x.tasks = []string{task("PM-001", "DEMO-PUMP-01", "7", "", "2026-11-20", "", "5")}
	dues, _ := duesOf(t, x)
	if dues["PM-001"].TolDays != 1 {
		t.Errorf("tol %d, want 1", dues["PM-001"].TolDays)
	}
}

func TestRunRate(t *testing.T) {
	cases := []struct {
		name   string
		assets []string
		meters []string
		want   float64
	}{
		{"last 30 days only", []string{"DEMO-PUMP-01,Pump,"}, []string{"DEMO-PUMP-01,2026-10-20,0", "DEMO-PUMP-01,2026-11-01,100", "DEMO-PUMP-01,2026-12-01,400"}, 10},
		{"default rate", []string{"DEMO-PUMP-01,Pump,7.5"}, nil, 7.5},
		{"one reading, no default", []string{"DEMO-PUMP-01,Pump,"}, []string{"DEMO-PUMP-01,2026-11-30,10"}, 0},
		{"same date twice", []string{"DEMO-PUMP-01,Pump,"}, []string{"DEMO-PUMP-01,2026-11-30,10", "DEMO-PUMP-01,2026-11-30,20"}, 0},
		{"reading after today ignored", []string{"DEMO-PUMP-01,Pump,"}, []string{"DEMO-PUMP-01,2026-11-21,0", "DEMO-PUMP-01,2026-12-01,100", "DEMO-PUMP-01,2026-12-05,900"}, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x := fixture{assets: tc.assets, meters: tc.meters, capacity: defaultCapacity()}
			rates, _ := assetRates(mustLoad(t, x.write(t)), today)
			if got := rates["DEMO-PUMP-01"].rate; got != tc.want {
				t.Errorf("rate %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPM005MeterReset(t *testing.T) {
	x := baseFixture()
	x.meters = []string{"DEMO-PUMP-01,2026-11-25,100", "DEMO-PUMP-01,2026-11-26,200",
		"DEMO-PUMP-01,2026-11-27,50", "DEMO-PUMP-01,2026-11-30,80", "DEMO-PUMP-01,2026-12-01,90"}
	rates, findings := assetRates(mustLoad(t, x.write(t)), today)
	if !reflect.DeepEqual(codes(findings), []string{"PM005"}) {
		t.Fatalf("findings %v", findings)
	}
	want := "DEMO-PUMP-01: reading 50 on 2026-11-27 is lower than 200 on 2026-11-26"
	if findings[0].Message != want {
		t.Errorf("message %q", findings[0].Message)
	}
	if rates["DEMO-PUMP-01"].rate != 10 {
		t.Errorf("rate %v, want 10", rates["DEMO-PUMP-01"].rate)
	}
	// No drop: no PM005.
	if _, f := assetRates(mustLoad(t, baseFixture().write(t)), today); len(f) != 0 {
		t.Errorf("unexpected %v", f)
	}
}

func TestPM030NoRate(t *testing.T) {
	x := fixture{assets: []string{"DEMO-PUMP-01,Pump,"}, capacity: defaultCapacity(), tasks: []string{
		task("PM-001", "DEMO-PUMP-01", "", "500", "2026-11-20", "0", "10"),
		task("PM-002", "DEMO-PUMP-01", "30", "500", "2026-11-20", "0", "10"),
	}}
	dues, findings := duesOf(t, x)
	if _, ok := dues["PM-001"]; ok {
		t.Error("meter-only task without rate must be left out")
	}
	if dues["PM-002"].Basis != "calendar" {
		t.Errorf("basis %q", dues["PM-002"].Basis)
	}
	want := []string{"PM-001: no run rate for DEMO-PUMP-01, meter basis skipped; task left out",
		"PM-002: no run rate for DEMO-PUMP-01, meter basis skipped"}
	var got []string
	for _, f := range findings {
		got = append(got, f.Message)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings %v", got)
	}
}

func TestBothBasis(t *testing.T) {
	x := fixture{assets: []string{"DEMO-PUMP-01,Pump,10"}, capacity: defaultCapacity(), tasks: []string{
		task("PM-001", "DEMO-PUMP-01", "30", "500", "2026-11-20", "0", "10"),
		task("PM-002", "DEMO-PUMP-01", "90", "500", "2026-11-20", "0", "10"),
		task("PM-003", "DEMO-PUMP-01", "50", "500", "2026-11-20", "0", "10"),
	}}
	dues, _ := duesOf(t, x)
	cases := []struct{ id, basis, nominal string }{
		{"PM-001", "both:calendar", "2026-12-20"},
		{"PM-002", "both:meter", "2027-01-09"},
		{"PM-003", "both:calendar", "2027-01-09"}, // tie goes to calendar
	}
	for _, tc := range cases {
		if d := dues[tc.id]; d.Basis != tc.basis || d.Nominal != mustDay(tc.nominal) {
			t.Errorf("%s: %s %s, want %s %s", tc.id, d.Basis, d.Nominal, tc.basis, tc.nominal)
		}
	}
}

func TestNegativeRemainingGivesPastDate(t *testing.T) {
	x := baseFixture()
	x.meters = []string{"DEMO-PUMP-01,2026-11-21,910", "DEMO-PUMP-01,2026-12-01,1010"}
	x.tasks = []string{task("PM-001", "DEMO-PUMP-01", "", "100", "2026-11-20", "900", "10")}
	dues, _ := duesOf(t, x)
	if got := dues["PM-001"].Nominal; got != mustDay("2026-11-30") {
		t.Errorf("nominal %s", got)
	}
}

func TestStatusBoundaries(t *testing.T) {
	cases := []struct {
		ws, we, nominal int
		want            string
	}{
		{-3, 0, -1, "due"},
		{-4, -1, -2, "overdue"},
		{27, 33, 30, "upcoming"},
		{28, 34, 31, "planned"},
	}
	for _, tc := range cases {
		got := statusOf(today, today+Day(tc.ws), today+Day(tc.we), today+Day(tc.nominal))
		if got != tc.want {
			t.Errorf("%+v: %s", tc, got)
		}
	}
}

func TestPM010Overdue(t *testing.T) {
	x := baseFixture()
	x.tasks = []string{task("PM-001", "DEMO-PUMP-01", "30", "", "2026-10-01", "", "10")}
	_, findings := duesOf(t, x)
	if len(findings) != 1 || findings[0].Line() != "PM010 warning: PM-001: overdue, nominal due 2026-10-31, 31 days late" {
		t.Errorf("findings %v", findings)
	}
	if _, f := duesOf(t, baseFixture()); len(f) != 0 {
		t.Errorf("clean fixture gives %v", f)
	}
}

// --- Occurrences ---

func TestOccurrences(t *testing.T) {
	dues, _ := analyze(mustLoad(t, baseFixture().write(t)), today)
	byTask := map[string][]Occurrence{}
	for _, o := range occurrences(dues, today, 12) {
		byTask[o.TaskID] = append(byTask[o.TaskID], o)
	}
	cases := []struct {
		id   string
		want []string
	}{
		{"PM-001", []string{"2026-12-01", "2026-12-31", "2027-01-30"}},
		{"PM-002", []string{"2026-12-08", "2027-01-09", "2027-02-10"}}, // step ceil(500/16) = 32
	}
	for _, tc := range cases {
		var got []string
		for i, o := range byTask[tc.id] {
			got = append(got, o.Nominal.String())
			if o.N != i+1 {
				t.Errorf("%s occurrence number %d at %d", tc.id, o.N, i)
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v", tc.id, got)
		}
	}
	if byTask["PM-002"][1].WindowStart != mustDay("2027-01-06") {
		t.Errorf("window start %s", byTask["PM-002"][1].WindowStart)
	}
}

func TestHorizonCutAndIsoWeek(t *testing.T) {
	s, e := horizon(today, 2)
	if s != mustDay("2026-11-30") || e != mustDay("2026-12-13") {
		t.Errorf("horizon %s %s", s, e)
	}
	cases := map[string]string{"2026-12-28": "2026-W53", "2027-01-03": "2026-W53", "2027-01-04": "2027-W01"}
	for d, w := range cases {
		if got := mustDay(d).ISOWeek(); got != w {
			t.Errorf("%s: %s", d, got)
		}
	}
	if got, _ := horizon(mustDay("2026-12-30"), 1); got != mustDay("2026-12-28") {
		t.Errorf("monday %s", got)
	}
}

func TestOverdueWindowIsToday(t *testing.T) {
	x := baseFixture()
	x.tasks = []string{"PM-001,DEMO-PUMP-01,x,MECH,1,30,,10,2026-10-01,"}
	dues, _ := analyze(mustLoad(t, x.write(t)), today)
	o := occurrences(dues, today, 12)
	if o[0].Nominal != mustDay("2026-10-31") || o[0].WindowStart != today || o[0].WindowEnd != today {
		t.Errorf("first %+v", o[0])
	}
	if o[1].WindowStart != mustDay("2026-11-27") || o[1].WindowEnd != mustDay("2026-12-03") {
		t.Errorf("second %+v", o[1])
	}
}

// --- Leveling rules 6 to 10 ---

var w49 = mustDay("2026-11-30")

func occ(id string, n int, nominal, ws, we Day, est float64) Occurrence {
	return Occurrence{id, n, nominal, ws, we, "MECH", est}
}

func capWeeks(hours ...float64) map[capKey]float64 {
	m := map[capKey]float64{}
	for i, h := range hours {
		m[capKey{w49 + Day(7*i), "MECH"}] = h
	}
	return m
}

func TestLevelSortOrder(t *testing.T) {
	we := w49 + 2
	occs := []Occurrence{occ("B", 1, w49+2, w49, we, 1), occ("A", 2, w49+2, w49, we, 1),
		occ("A", 1, w49+2, w49, we, 1), occ("C", 1, w49+2, w49, we, 5), occ("Z", 1, w49+2, w49, w49+3, 9)}
	r := level(occs, capWeeks(100), today, 4)
	var got []string
	for _, p := range r.Placements {
		got = append(got, p.Occ.TaskID+string(rune('0'+p.Occ.N)))
	}
	if want := []string{"C1", "A1", "A2", "B1", "Z1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v", got)
	}
}

func TestLevelWeekChoice(t *testing.T) {
	w50 := w49 + 7
	cases := []struct {
		name     string
		nominal  Day
		est      float64
		capacity map[capKey]float64
		week     Day
		flag     string
	}{
		{"lowest ratio wins", w49 + 5, 10, capWeeks(40, 100), w50, ""},
		{"tie goes to nominal week", w50 + 1, 10, capWeeks(40, 40), w50, ""},
		{"tie with nominal in first week", w49 + 6, 10, capWeeks(40, 40), w49, ""},
		{"zero capacity week skipped", w49 + 5, 2, capWeeks(0, 40), w50, ""},
		{"PM020 when nothing fits", w49 + 5, 50, capWeeks(40, 40), w49, "PM020"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := level([]Occurrence{occ("A", 1, tc.nominal, w49+5, w50+2, tc.est)}, tc.capacity, today, 4)
			p := r.Placements[0]
			if p.WeekChosen != tc.week || p.Flag != tc.flag {
				t.Errorf("week %s flag %q, want %s %q", p.WeekChosen, p.Flag, tc.week, tc.flag)
			}
		})
	}
}

func TestPM020FallbackToLowestLoad(t *testing.T) {
	a := occ("A", 1, w49+2, w49, w49+3, 5)
	b := occ("B", 1, w49+5, w49+5, w49+9, 50)
	r := level([]Occurrence{a, b}, capWeeks(40, 40), today, 4)
	var pb Placement
	for _, p := range r.Placements {
		if p.Occ.TaskID == "B" {
			pb = p
		}
	}
	if pb.WeekChosen != w49+7 || pb.Flag != "PM020" {
		t.Errorf("B placed %s %q", pb.WeekChosen, pb.Flag)
	}
	if len(r.Findings) != 1 || r.Findings[0].Message != "MECH week 2026-W50: load 50.00 h is over capacity 40.00 h" {
		t.Errorf("findings %v", r.Findings)
	}
	// Under capacity: no PM020.
	if r := level([]Occurrence{a}, capWeeks(40, 40), today, 4); len(r.Findings) != 0 {
		t.Errorf("unexpected %v", r.Findings)
	}
}

func TestPM021OutsideHorizon(t *testing.T) {
	o := occ("A", 1, mustDay("2026-11-03"), mustDay("2026-11-01"), mustDay("2026-11-05"), 1)
	r := level([]Occurrence{o}, capWeeks(40), today, 4)
	p := r.Placements[0]
	if p.Flag != "PM021" || p.WeekChosen != w49 || p.Scheduled != w49 {
		t.Errorf("placement %+v", p)
	}
	want := "A occurrence 1: window 2026-11-01..2026-11-05 is outside the horizon, placed in 2026-W49"
	if len(r.Findings) != 1 || r.Findings[0].Message != want {
		t.Errorf("findings %v", r.Findings)
	}
}

func sampleResult(t *testing.T, occsFn func([]Occurrence) []Occurrence) *Result {
	d := mustLoad(t, filepath.Join("samples", "plant"))
	dues, _ := analyze(d, today)
	return level(occsFn(occurrences(dues, today, 12)), d.Capacity, today, 12)
}

func TestSampleLoadsAndWindows(t *testing.T) {
	r := sampleResult(t, func(o []Occurrence) []Occurrence { return o })
	for _, c := range r.Crafts {
		if diff := pySum(r.Before[c]) - pySum(r.After[c]); diff > 1e-9 || diff < -1e-9 {
			t.Errorf("%s before and after sums differ by %v", c, diff)
		}
		pb, pa, rb, ra := r.Stats(c)
		if pa >= pb || ra >= rb {
			t.Errorf("%s peak %v -> %v ratio %v -> %v", c, pb, pa, rb, ra)
		}
	}
	for _, p := range r.Placements {
		if p.Scheduled < p.Occ.WindowStart || p.Scheduled > p.Occ.WindowEnd {
			t.Errorf("%+v outside its window", p)
		}
	}
}

func TestDeterministicSchedule(t *testing.T) {
	first := csvText(scheduleCols, scheduleRecords(sampleResult(t, func(o []Occurrence) []Occurrence { return o })))
	second := csvText(scheduleCols, scheduleRecords(sampleResult(t, func(o []Occurrence) []Occurrence {
		rand.New(rand.NewSource(1)).Shuffle(len(o), func(i, j int) { o[i], o[j] = o[j], o[i] })
		return o
	})))
	if first != second {
		t.Error("schedule depends on input order")
	}
}

// --- Command line ---

func TestExitCodes(t *testing.T) {
	clean := baseFixture()
	cases := []struct {
		name string
		args func(t *testing.T) []string
		want int
		err  string
	}{
		{"no command", func(t *testing.T) []string { return nil }, 2, "usage"},
		{"unknown command", func(t *testing.T) []string { return []string{"plan"} }, 2, "invalid choice"},
		{"wrong option", func(t *testing.T) []string { return []string{"due", "--data", "x", "--color", "red"} }, 2, "color"},
		{"missing --data", func(t *testing.T) []string { return []string{"due"} }, 2, "--data"},
		{"bad format", func(t *testing.T) []string { return []string{"due", "--data", "x", "--format", "xml"} }, 2, "invalid choice"},
		{"bad --today", func(t *testing.T) []string { return []string{"due", "--data", "x", "--today", "2026-1-1"} }, 2, "bad date '2026-1-1'"},
		{"bad --weeks", func(t *testing.T) []string { return []string{"level", "--data", "x", "--weeks", "many"} }, 2, "weeks"},
		{"extra argument", func(t *testing.T) []string { return []string{"due", "--data", "x", "more"} }, 2, "unrecognized"},
		{"missing folder", func(t *testing.T) []string {
			return []string{"due", "--data", filepath.Join(t.TempDir(), "none"), "--today", "2026-12-01"}
		}, 2, "assets.csv: file not found"},
		{"empty file", func(t *testing.T) []string {
			dir := clean.write(t)
			os.WriteFile(filepath.Join(dir, "tasks.csv"), nil, 0o644)
			return []string{"due", "--data", dir, "--today", "2026-12-01"}
		}, 2, "tasks.csv: missing column task_id, asset_id"},
		{"bad value", func(t *testing.T) []string {
			x := baseFixture()
			x.meters = []string{"DEMO-COMP-02,2026-11-21,lots"}
			return []string{"level", "--data", x.write(t), "--today", "2026-12-01"}
		}, 2, "PM001 error: meters.csv line 2: bad number 'lots'"},
		{"clean due", func(t *testing.T) []string { return []string{"due", "--data", clean.write(t), "--today", "2026-12-01"} }, 0, ""},
		{"clean overdue", func(t *testing.T) []string {
			return []string{"overdue", "--data", clean.write(t), "--today", "2026-12-01"}
		}, 0, ""},
		{"clean level", func(t *testing.T) []string {
			return []string{"level", "--data", clean.write(t), "--today", "2026-12-01"}
		}, 0, ""},
		{"check is always 0", func(t *testing.T) []string {
			return []string{"check", "--data", filepath.Join("samples", "plant"), "--today", "2026-12-01"}
		}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errText := runCLI(tc.args(t)...)
			if code != tc.want {
				t.Errorf("exit %d, want %d (stderr %q)", code, tc.want, errText)
			}
			if !strings.Contains(errText, tc.err) {
				t.Errorf("stderr %q does not contain %q", errText, tc.err)
			}
			if tc.want == 2 && out != "" {
				t.Errorf("stdout must be empty on exit 2, got %q", out)
			}
		})
	}
}

func TestUpcomingWindow(t *testing.T) {
	dir := baseFixture().write(t)
	cases := []struct {
		days string
		want []string
	}{{"7", []string{"PM-001", "PM-002"}}, {"3", []string{"PM-001"}}, {"-3", nil}}
	for _, tc := range cases {
		_, out, _ := runCLI("upcoming", "--data", dir, "--today", "2026-12-01", "--days", tc.days, "--format", "csv")
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
			got = append(got, strings.Split(line, ",")[0])
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("--days %s: %v", tc.days, got)
		}
	}
}

func TestDemo(t *testing.T) {
	code, out, _ := runCLI("demo")
	if code != 0 {
		t.Fatalf("demo exit %d", code)
	}
	for _, want := range []string{
		"$ go run . level --weeks 12 --data samples/plant --today 2026-12-01",
		"ELEC peak 76.50 -> 64.50 h, peak/avg 6.98 -> 5.89",
		"LUBE peak 32.50 -> 16.50 h, peak/avg 3.42 -> 1.74",
		"MECH peak 45.00 -> 28.00 h, peak/avg 2.88 -> 1.79",
		"PM020 warning: ELEC week 2026-W51: load 64.50 h is over capacity 40.00 h",
		"(exit 1)", "(exit 0)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("demo output lacks %q", want)
		}
	}
}

// --- Format helpers ---

func TestFormatHelpers(t *testing.T) {
	cases := []struct{ got, want string }{
		{pyFloat(40), "40.0"},
		{pyFloat(roundTo(6.976, 2)), "6.98"},
		{pyFloat(1.5), "1.5"},
		{pyG(24.8), "24.8"},
		{pyG(2443.7), "2443.7"},
		{pyG(10), "10"},
		{pyG(1234567), "1.23457e+06"},
		{jsonString("a\"b\\c\n\u00e9"), `"a\"b\\c\n\u00e9"`},
		{csvText([]string{"a", "b"}, []record{{"a": "x, y", "b": 2.5}}), "a,b\n\"x, y\",2.50\n"},
		{cell(nil), ""},
		{strings.Join([]string{strconvHalfUp(2.5), strconvHalfUp(3.4999999999), strconvCeil(7.0000000001)}, " "), "3 4 7"}, // 3.4999999999 rounds to 3.5 at 9 decimals first
	}
	for i, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("case %d: %q, want %q", i, tc.got, tc.want)
		}
	}
}

func strconvHalfUp(x float64) string { return cell(halfUp(x)) }
func strconvCeil(x float64) string   { return cell(ceilDays(x)) }

func TestParseNumbers(t *testing.T) {
	cases := []struct {
		in string
		ok bool
		v  float64
	}{{"1_000", true, 1000}, {"0x10", false, 0}, {"1e3", true, 1000}, {"_1", false, 0}, {".5", true, 0.5}, {"abc", false, 0}}
	for _, tc := range cases {
		v, err := parsePyFloat(tc.in)
		if (err == nil) != tc.ok || (tc.ok && v != tc.v) {
			t.Errorf("%q: %v %v", tc.in, v, err)
		}
	}
}
