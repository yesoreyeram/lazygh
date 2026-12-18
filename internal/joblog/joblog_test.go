package joblog

import (
	"strings"
	"testing"
	"time"
)

const sample = "\ufeff2026-12-18T10:00:00.1234567Z ##[group]Run go test ./...\r\n" +
	"2026-12-18T10:00:00.2000000Z ##[command]go test ./...\n" +
	"2026-12-18T10:00:01.0000000Z ##[endgroup]\n" +
	"2026-12-18T10:00:02.0000000Z --- FAIL: TestX (0.00s)\n" +
	"2026-12-18T10:00:03.0000000Z 10%\r50%\r100%\n" +
	"2026-12-18T10:00:04.0000000Z ##[warning]deprecated input\n" +
	"2026-12-18T10:00:05.0000000Z ##[error]Process completed with exit code 1.\n" +
	"no timestamp here\n"

func TestParse(t *testing.T) {
	got, dropped := Parse(sample)
	if dropped {
		t.Error("dropped = true for a short log")
	}
	want := []struct {
		kind Kind
		text string
	}{
		{Group, "Run go test ./..."},
		{Command, "go test ./..."},
		{Plain, "--- FAIL: TestX (0.00s)"},
		{Plain, "100%"},
		{Warning, "deprecated input"},
		{Error, "Process completed with exit code 1."},
		{Plain, "no timestamp here"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Text != w.text {
			t.Errorf("line %d = %v %q, want %v %q", i, got[i].Kind, got[i].Text, w.kind, w.text)
		}
	}
	if want := time.Date(2026, 12, 18, 10, 0, 0, 123456700, time.UTC); !got[0].Time.Equal(want) {
		t.Errorf("time = %v, want %v", got[0].Time, want)
	}
	if want := time.Date(2026, 12, 18, 10, 0, 3, 0, time.UTC); !got[3].Time.Equal(want) {
		t.Errorf("progress line time = %v, want %v", got[3].Time, want)
	}
	if !got[6].Time.IsZero() {
		t.Errorf("untimed line has time %v", got[6].Time)
	}
}

func TestParseEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{"empty", "", 0},
		{"only BOM", "\ufeff", 0},
		{"blank line kept", "a\n\nb", 3},
		{"not a timestamp", "2026-xx text", 1},
		{"short first word", "ok go", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := Parse(tt.raw); len(got) != tt.want {
				t.Errorf("Parse(%q) = %d lines, want %d", tt.raw, len(got), tt.want)
			}
		})
	}
	if got, _ := Parse("2026-xx text"); got[0].Text != "2026-xx text" {
		t.Errorf("text = %q, want the line unchanged", got[0].Text)
	}
}

func TestErrorsAndFirstAt(t *testing.T) {
	lines, _ := Parse(sample)
	if got := Errors(lines); len(got) != 1 || got[0] != 5 {
		t.Errorf("Errors = %v, want [5]", got)
	}
	tests := []struct {
		at     time.Time
		want   int
		wantOK bool
	}{
		{time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), 0, true},
		{time.Date(2026, 12, 18, 10, 0, 2, 0, time.UTC), 2, true},
		{time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC), 0, false},
	}
	for _, tt := range tests {
		got, ok := FirstAt(lines, tt.at)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("FirstAt(%v) = %d, %v; want %d, %v", tt.at, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestParseKeepsTheLastMaxLines(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantLines   int
		wantDropped bool
		wantLast    string
	}{
		{"exactly MaxLines", strings.Repeat("x\n", MaxLines-1) + "end", MaxLines, false, "end"},
		{"blank lines past the cap", strings.Repeat("\n", 3*MaxLines) + "end", MaxLines, true, "end"},
		{"one over", "first\n" + strings.Repeat("x\n", MaxLines-1) + "end", MaxLines, true, "end"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, dropped := Parse(tt.raw)
			if len(lines) != tt.wantLines || dropped != tt.wantDropped {
				t.Fatalf("got %d lines, dropped=%v; want %d, %v", len(lines), dropped, tt.wantLines, tt.wantDropped)
			}
			if last := lines[len(lines)-1].Text; last != tt.wantLast {
				t.Errorf("last line = %q, want %q", last, tt.wantLast)
			}
			if lines[0].Text == "first" {
				t.Error("kept the first line of an over-long log")
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add(sample)
	f.Add("##[endgroup]\n\r\r\n2026-12-18T10:00:00Z ##[error]")
	f.Fuzz(func(t *testing.T, raw string) {
		lines, _ := Parse(raw)
		if len(lines) > MaxLines {
			t.Fatalf("kept %d lines, more than MaxLines", len(lines))
		}
		for _, i := range Errors(lines) {
			if lines[i].Kind != Error {
				t.Fatalf("Errors returned non-error line %d", i)
			}
		}
		for _, l := range lines {
			for _, c := range l.Text {
				if c == '\n' || c == '\r' {
					t.Fatalf("line text %q holds a line break", l.Text)
				}
			}
		}
	})
}
