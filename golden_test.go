package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// goldenRun is one line of golden/cases.txt: case, name, exit code, arguments.
type goldenRun struct {
	dir, name string
	code      int
	args      []string
}

func readCases(t *testing.T) []goldenRun {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("golden", "cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []goldenRun
	for _, line := range strings.Split(normalize(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		code, err := strconv.Atoi(f[2])
		if err != nil {
			t.Fatalf("bad exit code in %q", line)
		}
		out = append(out, goldenRun{f[0], f[1], code, f[3:]})
	}
	return out
}

func normalize(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }

// readGolden gives the file text, or "" when the file does not exist (empty stream).
func readGolden(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return normalize(raw)
}

func runGoldenCase(t *testing.T, dir string) {
	runs := 0
	for _, g := range readCases(t) {
		if g.dir != dir {
			continue
		}
		runs++
		g := g
		t.Run(g.name, func(t *testing.T) {
			base := filepath.Join("golden", g.dir)
			outFile := ""
			args := make([]string, 0, len(g.args)+2)
			for _, a := range g.args {
				if a == "OUT" {
					outFile = filepath.Join(t.TempDir(), "schedule.csv")
					a = outFile
				}
				args = append(args, a)
			}
			args = append(args, "--data", filepath.Join(base, "input"))
			var stdout, stderr bytes.Buffer
			code := run(args, &stdout, &stderr)
			if code != g.code {
				t.Errorf("exit code %d, want %d", code, g.code)
			}
			compareText(t, "stdout", stdout.String(), readGolden(t, filepath.Join(base, g.name+".out")))
			compareText(t, "stderr", stderr.String(), readGolden(t, filepath.Join(base, g.name+".err")))
			if outFile != "" {
				got, err := os.ReadFile(outFile)
				if err != nil {
					t.Fatal(err)
				}
				compareText(t, "--out file", normalize(got),
					readGolden(t, filepath.Join(base, g.name+".schedule.csv")))
			}
		})
	}
	if runs == 0 {
		t.Fatalf("no golden runs for case %s", dir)
	}
}

func compareText(t *testing.T, what, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("%s differs at line %d:\n got: %q\nwant: %q", what, i+1, g, w)
			return
		}
	}
}

// One test per golden case. Each runs every command line of that case.
func TestGoldenPlant(t *testing.T)    { runGoldenCase(t, "plant") }
func TestGoldenClean(t *testing.T)    { runGoldenCase(t, "clean") }
func TestGoldenEdge(t *testing.T)     { runGoldenCase(t, "edge") }
func TestGoldenBadInput(t *testing.T) { runGoldenCase(t, "badinput") }
