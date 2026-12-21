package diff

import "testing"

func FuzzParsePatch(f *testing.F) {
	f.Add(samplePatch, 0)
	f.Add("@@ -0,0 +1,2 @@\n+a\n+b\n@@ -10,2 +12,1 @@\n-c\n d", 3)
	f.Add("@@ -1,99999999999999999999 +1 @@\n a", 1)
	f.Add("\x1b[31m@@ -1 +1 @@\n+\x00", 5)
	f.Fuzz(func(t *testing.T, patch string, maxRows int) {
		if maxRows < 0 || maxRows > 10_000 {
			maxRows = 0
		}
		rows, truncated := Parse(patch, maxRows)
		if maxRows > 0 && len(rows) > maxRows {
			t.Fatalf("got %d rows, limit %d", len(rows), maxRows)
		}
		if truncated && maxRows == 0 {
			t.Fatal("truncated without a limit")
		}
		for _, r := range rows {
			line, side, ok := r.Anchor()
			if ok != r.Commentable() {
				t.Fatalf("Anchor ok=%v disagrees with Commentable for %+v", ok, r)
			}
			if ok && (line <= 0 || (side != "LEFT" && side != "RIGHT")) {
				t.Fatalf("invalid anchor %d %s for %+v", line, side, r)
			}
		}
	})
}

// FuzzSpanAnchor: any selection of any patch yields either an error or a range GitHub accepts,
// with both ends on commentable rows.
func FuzzSpanAnchor(f *testing.F) {
	f.Add(samplePatch, 0, 9)
	f.Add("@@ -1,3 +1,3 @@\n+a\n-b\n c", 1, 3)
	f.Add("@@ -1 +1 @@\n-a\n@@ -9 +9 @@\n+b", 1, 3)
	f.Add("@@ -1,99999999999999999999 +1 @@\n a\n b", -5, 99)
	f.Fuzz(func(t *testing.T, patch string, from, to int) {
		rows, _ := Parse(patch, 200)
		span, err := SpanAnchor(rows, from, to)
		if err != nil {
			return
		}
		if span.Line <= 0 || (span.Side != "LEFT" && span.Side != "RIGHT") {
			t.Fatalf("invalid end %+v", span)
		}
		switch {
		case span.StartLine == 0 && span.StartSide == "":
		case span.StartSide == span.Side && span.StartLine > 0 && span.StartLine < span.Line:
		case span.StartSide == "LEFT" && span.Side == "RIGHT" && span.StartLine > 0:
		default:
			t.Fatalf("range GitHub would refuse: %+v", span)
		}
	})
}
