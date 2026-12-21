package diff

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/github"
)

const samplePatch = `@@ -38,6 +38,8 @@ export function renderPanel(panel, data) {
   const opts = useOptions(panel);

-  if (!data) return null;
+  if (!data?.series.length) {
+    return <EmptyState />;
+  }
   return <Viz data={data} />;
\ No newline at end of file`

func TestParseLineNumbersAndAnchors(t *testing.T) {
	rows, truncated := Parse(samplePatch, 0)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	type want struct {
		kind        Kind
		old, new    int
		line        int
		side        github.Side
		commentable bool
	}
	wants := []want{
		{kind: KindHunk},
		{kind: KindContext, old: 38, new: 38, line: 38, side: github.SideRight, commentable: true},
		{kind: KindContext, old: 39, new: 39, line: 39, side: github.SideRight, commentable: true}, // trimmed empty context line
		{kind: KindDel, old: 40, line: 40, side: github.SideLeft, commentable: true},
		{kind: KindAdd, new: 40, line: 40, side: github.SideRight, commentable: true},
		{kind: KindAdd, new: 41, line: 41, side: github.SideRight, commentable: true},
		{kind: KindAdd, new: 42, line: 42, side: github.SideRight, commentable: true},
		{kind: KindContext, old: 41, new: 43, line: 43, side: github.SideRight, commentable: true},
		{kind: KindMeta},
	}
	if len(rows) != len(wants) {
		t.Fatalf("got %d rows, want %d", len(rows), len(wants))
	}
	for i, w := range wants {
		r := rows[i]
		line, side, ok := r.Anchor()
		if r.Kind != w.kind || r.OldLine != w.old || r.NewLine != w.new || ok != w.commentable || line != w.line || side != w.side {
			t.Errorf("row %d = %+v anchor(%d,%s,%v), want %+v", i, r, line, side, ok, w)
		}
	}
	if rows[3].Text != "  if (!data) return null;" {
		t.Errorf("prefix not stripped: %q", rows[3].Text)
	}
}

func TestParseMultipleHunksAndNewFile(t *testing.T) {
	patch := "@@ -0,0 +1,2 @@\n+a\n+b\n@@ -10,2 +12,1 @@ func x()\n-c\n d"
	rows, _ := Parse(patch, 0)
	got := make([]string, 0, len(rows))
	for _, r := range rows {
		line, side, _ := r.Anchor()
		got = append(got, string(side)+":"+strconv.Itoa(line))
	}
	want := ":0 RIGHT:1 RIGHT:2 :0 LEFT:10 RIGHT:12"
	if strings.Join(got, " ") != want {
		t.Errorf("anchors = %q, want %q", strings.Join(got, " "), want)
	}
}

func TestParseRejectsMalformedHunks(t *testing.T) {
	tests := []string{
		"@@ -x +1 @@\n+a",
		"@@ -1 +1\n+a",
		"+a without a hunk",
		"@@ -1,2 +y,3 @@\n a",
	}
	for _, patch := range tests {
		rows, _ := Parse(patch, 0)
		for _, r := range rows {
			if r.Commentable() {
				t.Errorf("Parse(%q) produced commentable row %+v", patch, r)
			}
		}
	}
}

func TestParseTruncates(t *testing.T) {
	rows, truncated := Parse("@@ -1,3 +1,3 @@\n a\n b\n c", 2)
	if !truncated || len(rows) != 2 {
		t.Errorf("rows=%d truncated=%v", len(rows), truncated)
	}
	if rows, truncated := Parse("", 10); rows != nil || truncated {
		t.Error("empty patch should give no rows")
	}
}

func TestCRLF(t *testing.T) {
	rows, _ := Parse("@@ -1 +1 @@\r\n-a\r\n+b\r\n", 0)
	if len(rows) != 3 || rows[1].Text != "a" || rows[2].Text != "b" {
		t.Errorf("rows = %+v", rows)
	}
}

// Parse must stop reading at the row cap: splitting the whole patch first allocated a slice
// header per line (16 MB here) even when only maxRows rows are kept.
func TestParseStopsReadingAtCap(t *testing.T) {
	patch := "@@ -1,1 +1,1 @@\n" + strings.Repeat("+x\n", 1_000_000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rows, truncated := Parse(patch, 10)
	runtime.ReadMemStats(&after)
	if len(rows) != 10 || !truncated {
		t.Fatalf("got %d rows, truncated %v; want 10, true", len(rows), truncated)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 64<<10 {
		t.Errorf("Parse allocated %d bytes for 10 rows of a 1,000,000-line patch", allocated)
	}
}
