package catalog

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"testing"
)

// The task fixture: editors moved chapters on both editions; the merge
// must detect the cross-move conflict and report the disrupted bookmark
// (which jumps to another fold sheet) plus both actual page orders.
func TestMergeFoldoutFixture(t *testing.T) {
	data, err := os.ReadFile("task/merge-foldout.json")
	if err != nil {
		t.Fatal(err)
	}
	c := newTestClient()

	code, body := c.post(t, "/merge", data)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var out MergeOutcome
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}

	if out.Merged {
		t.Fatalf("expected conflict, got merge: %+v", out)
	}
	if want := []string{"p2", "blank", "p1"}; !reflect.DeepEqual(out.OrderLR, want) {
		t.Fatalf("orderLR: want %v, got %v", want, out.OrderLR)
	}
	if want := []string{"blank", "p2", "p1"}; !reflect.DeepEqual(out.OrderRL, want) {
		t.Fatalf("orderRL: want %v, got %v", want, out.OrderRL)
	}
	if out.Conflict == nil {
		t.Fatal("expected a disrupted bookmark")
	}
	if out.Conflict.ID != "anchor" {
		t.Fatalf("conflict bookmark: want anchor, got %s", out.Conflict.ID)
	}
	if out.Conflict.PageLR != "p1" || out.Conflict.PageRL != "p1" {
		t.Fatalf("bookmark should resolve to p1 in both orders, got %+v", out.Conflict)
	}
	// The bookmark's page lands on different fold sheets between orders.
	if out.Conflict.SheetLR != 2 || out.Conflict.SheetRL != 3 {
		t.Fatalf("sheet jump: want 2 -> 3, got %+v", out.Conflict)
	}
	// Both paper expansions are reported for the conflicting orders.
	if len(out.PaperLR) == 0 || len(out.PaperRL) == 0 {
		t.Fatal("both paper expansions must be reported on conflict")
	}
}

// Non-interfering moves auto-merge; both editions' results are committed
// atomically as one new generation.
func TestMergeBranchesAutoMergeAtomicCommit(t *testing.T) {
	c := newTestClient()

	c.seed(t, [][]any{
		{"a", 1, 1}, {"b", 2, 1}, {"c", 3, 1}, {"d", 4, 1}, {"e", 5, 1}, {"f", 6, 1},
	})
	c.post(t, "/branches", map[string]any{"name": "L"})
	c.post(t, "/branches", map[string]any{"name": "R"})
	c.post(t, "/branches/L/ops", map[string]any{"kind": "move", "id": "a", "count": 1, "before": ""})
	c.post(t, "/branches/R/ops", map[string]any{"kind": "move", "id": "c", "count": 1, "before": "e"})

	code, body := c.post(t, "/merge-branches", map[string]any{"left": "L", "right": "R"})
	if code != http.StatusOK {
		t.Fatalf("merge-branches: %d %s", code, body)
	}
	var out MergeOutcome
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Merged {
		t.Fatalf("expected auto-merge, got conflict: %+v", out.Conflict)
	}
	want := []string{"b", "d", "c", "e", "f", "a"}
	if !reflect.DeepEqual(out.OrderLR, want) {
		t.Fatalf("merged order: want %v, got %v", want, out.OrderLR)
	}
	if out.Generation != 2 {
		t.Fatalf("merged generation: want 2, got %d", out.Generation)
	}

	// Both editions saved atomically: paper expansion exists for gen 2.
	var paper struct {
		Panels []Panel `json:"panels"`
	}
	c.get(t, "/paper?gen=2", &paper)
	if len(paper.Panels) == 0 {
		t.Fatal("paper expansion must be committed together with the screen version")
	}
	// Screen version at gen 2 reflects the merged order.
	var look struct {
		Pages []string `json:"pages"`
	}
	c.get(t, "/lookup?number=6", &look)
	if len(look.Pages) != 1 || look.Pages[0] != "f" {
		t.Fatalf("lookup 6 after merge: want [f], got %v", look.Pages)
	}
}

// A conflicting merge saves nothing: generation and history stay put.
func TestMergeConflictSavesNothing(t *testing.T) {
	st := NewStore()
	pages := []Page{
		{ID: "p1", Number: 1, Folds: 2},
		{ID: "blank", Number: 0, Folds: 1},
		{ID: "p2", Number: 1, Folds: 1},
	}
	if _, err := st.Seed(pages); err != nil {
		t.Fatal(err)
	}
	st.AddBookmark(Bookmark{ID: "anchor", Left: "p1", Right: "p2", Bias: BiasLeft})
	left := []Op{{Kind: "move", ID: "p2", Before: "p1", Count: 1}}
	right := []Op{{Kind: "delete", ID: "p1"}, {Kind: "insert", ID: "p1", Number: 1, Folds: 2}}

	out, err := st.MergeAndCommit(1, left, right)
	if err != nil {
		t.Fatal(err)
	}
	if out.Merged {
		t.Fatal("expected conflict")
	}
	if gen := st.Generation(); gen != 1 {
		t.Fatalf("conflict must not commit: generation = %d, want 1", gen)
	}
	if _, ok := st.PaperAt(2); ok {
		t.Fatal("conflict must not save a paper expansion")
	}
}

// Invalid input aborts the merge before anything is computed or saved.
func TestMergeRejectsInvalidBase(t *testing.T) {
	bad := []Page{{ID: "x", Number: 1, Folds: 0}}
	if _, _, _, err := Merge(bad, nil, nil, nil); err != ErrBadFolds {
		t.Fatalf("want ErrBadFolds, got %v", err)
	}
}
