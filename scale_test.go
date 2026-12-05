package catalog

import (
	"bytes"
	"fmt"
	"testing"
)

// At 100k pages, moving a single page must only rewrite ranks in the
// covered interval — verified through the in-process HTTP API.
func TestScaleMoveRankRange(t *testing.T) {
	const n = 100000
	c := newTestClient()

	var buf bytes.Buffer
	buf.WriteString(`{"pages":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, `["p%06d",%d,1]`, i, i+1)
	}
	buf.WriteString(`]}`)
	code, body := c.post(t, "/seed", buf.Bytes())
	if code != 200 {
		t.Fatalf("seed status %d: %s", code, body)
	}

	// Move the page at index 50000 to just before the page at index 50100.
	code, body = c.post(t, "/op", map[string]any{
		"kind": "move", "id": "p050000", "count": 1, "before": "p050100",
	})
	if code != 200 {
		t.Fatalf("move failed: %d %s", code, body)
	}

	var rank struct {
		Lo    int `json:"lo"`
		Hi    int `json:"hi"`
		Count int `json:"count"`
	}
	c.get(t, "/debug/rank", &rank)
	if rank.Lo != 50000 || rank.Hi != 50099 || rank.Count != 100 {
		t.Fatalf("rank update range: got [%d,%d] count=%d, want [50000,50099] count=100",
			rank.Lo, rank.Hi, rank.Count)
	}
	if rank.Count >= n/10 {
		t.Fatalf("rank update touched %d of %d pages — not range-local", rank.Count, n)
	}

	// The moved page is found by reverse lookup at its natural number.
	var look struct {
		Pages []string `json:"pages"`
	}
	c.get(t, "/lookup?number=50001", &look)
	if len(look.Pages) != 1 || look.Pages[0] != "p050000" {
		t.Fatalf("lookup 50001: want [p050000], got %v", look.Pages)
	}

	// A bookmark bound before the move still resolves after it.
	c.post(t, "/bookmarks", map[string]any{"id": "tail", "left": "p099998", "right": "p099999", "bias": "left"})
	var res Resolved
	c.get(t, "/bookmarks/tail/position", &res)
	if !res.Ok || res.Page != "p099998" || res.Index != 99998 {
		t.Fatalf("tail bookmark: want p099998@99998, got %+v", res)
	}
}

// Rank ranges for insert and delete extend from the touched index to the
// end of the document.
func TestRankRangeInsertDelete(t *testing.T) {
	st := NewStore()
	pages := make([]Page, 0, 10)
	for i := 0; i < 10; i++ {
		pages = append(pages, Page{ID: fmt.Sprintf("p%d", i), Number: i + 1, Folds: 1})
	}
	if _, err := st.Seed(pages); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Apply(Op{Kind: "insert", ID: "x", After: "p2", Number: 99, Folds: 1}); !ok {
		t.Fatal("insert failed")
	}
	lo, hi, count := st.RankDebug()
	if lo != 3 || hi != 10 || count != 8 {
		t.Fatalf("insert rank range: got [%d,%d]=%d, want [3,10]=8", lo, hi, count)
	}
	if _, ok := st.Apply(Op{Kind: "delete", ID: "p5"}); !ok {
		t.Fatal("delete failed")
	}
	lo, hi, count = st.RankDebug()
	if lo != 6 || hi != 9 || count != 4 {
		t.Fatalf("delete rank range: got [%d,%d]=%d, want [6,9]=4", lo, hi, count)
	}
}
