package catalog

import (
	"slices"
	"testing"
)

// refApply is the independent array model: plain string slices, no shared
// code with the store. The exhaustive test cross-checks every pair of
// block moves against it.
func refApply(base []string, ops []Op) []string {
	cur := append([]string(nil), base...)
	idx := func(id string) int {
		for i, x := range cur {
			if x == id {
				return i
			}
		}
		return -1
	}
	for _, op := range ops {
		switch op.Kind {
		case "delete":
			if i := idx(op.ID); i >= 0 {
				cur = append(cur[:i], cur[i+1:]...)
			}
		case "insert":
			if i := idx(op.ID); i >= 0 {
				cur = append(cur[:i], cur[i+1:]...)
			}
			at := len(cur)
			if op.After != "" {
				ai := idx(op.After)
				if ai < 0 {
					continue
				}
				at = ai + 1
			}
			cur = append(cur, "")
			copy(cur[at+1:], cur[at:])
			cur[at] = op.ID
		case "move":
			s := idx(op.ID)
			if s < 0 {
				continue
			}
			c := op.Count
			if c < 1 {
				c = 1
			}
			if s+c > len(cur) {
				continue
			}
			t := len(cur)
			if op.Before != "" {
				bi := idx(op.Before)
				if bi < 0 || (bi >= s && bi < s+c) {
					continue
				}
				t = bi
			}
			block := append([]string(nil), cur[s:s+c]...)
			rest := append([]string(nil), cur[:s]...)
			rest = append(rest, cur[s+c:]...)
			nt := t
			if t > s {
				nt = t - c
			}
			out := append([]string(nil), rest[:nt]...)
			out = append(out, block...)
			out = append(out, rest[nt:]...)
			cur = out
		}
	}
	return cur
}

// Exhaustively enumerate crossing block moves on both branches and check
// the merge against the independent array model: both actual orders, and
// auto-merge exactly when the two application orders agree.
func TestCrossMoveExhaustive(t *testing.T) {
	baseIDs := []string{"a", "b", "c", "d", "e", "f"}
	base := make([]Page, len(baseIDs))
	for i, id := range baseIDs {
		base[i] = Page{ID: id, Number: i + 1, Folds: 1}
	}

	var moves []Op
	for s := 0; s < len(baseIDs); s++ {
		for l := 1; l <= 2 && s+l <= len(baseIDs); l++ {
			for tgt := 0; tgt <= len(baseIDs); tgt++ {
				if tgt >= s && tgt <= s+l {
					continue // no-op or into the moving block
				}
				op := Op{Kind: "move", ID: baseIDs[s], Count: l}
				if tgt < len(baseIDs) {
					op.Before = baseIDs[tgt]
				}
				moves = append(moves, op)
			}
		}
	}

	checked, autoMerged := 0, 0
	for _, L := range moves {
		for _, R := range moves {
			expLR := refApply(refApply(baseIDs, []Op{L}), []Op{R})
			expRL := refApply(refApply(baseIDs, []Op{R}), []Op{L})

			out, merged, paper, err := Merge(base, []Op{L}, []Op{R}, nil)
			if err != nil {
				t.Fatalf("L=%+v R=%+v: %v", L, R, err)
			}
			if !slices.Equal(out.OrderLR, expLR) {
				t.Fatalf("L=%+v R=%+v orderLR: got %v want %v", L, R, out.OrderLR, expLR)
			}
			if !slices.Equal(out.OrderRL, expRL) {
				t.Fatalf("L=%+v R=%+v orderRL: got %v want %v", L, R, out.OrderRL, expRL)
			}
			wantMerged := slices.Equal(expLR, expRL)
			if out.Merged != wantMerged {
				t.Fatalf("L=%+v R=%+v merged=%v want %v (LR=%v RL=%v)",
					L, R, out.Merged, wantMerged, expLR, expRL)
			}
			if out.Merged {
				autoMerged++
				if got := pageIDs(merged); !slices.Equal(got, expLR) {
					t.Fatalf("L=%+v R=%+v merged pages: got %v want %v", L, R, got, expLR)
				}
				wantPaper, err := ExpandPaper(merged)
				if err != nil || !slices.Equal(paper, wantPaper) {
					t.Fatalf("L=%+v R=%+v: committed paper expansion mismatch", L, R)
				}
			}
			checked++
		}
	}
	t.Logf("checked %d crossing move pairs, %d auto-merged", checked, autoMerged)
	if autoMerged == 0 {
		t.Fatal("expected at least some auto-merging pairs")
	}
}

// Mixed edits (delete/insert/move) across branches, checked against the
// independent model.
func TestCrossEditExhaustive(t *testing.T) {
	baseIDs := []string{"a", "b", "c", "d"}
	base := make([]Page, len(baseIDs))
	for i, id := range baseIDs {
		base[i] = Page{ID: id, Number: i + 1, Folds: 1}
	}
	edits := []Op{
		{Kind: "move", ID: "a", Count: 1, Before: "c"},
		{Kind: "move", ID: "d", Count: 1, Before: "a"},
		{Kind: "delete", ID: "b"},
		{Kind: "delete", ID: "c"},
		{Kind: "insert", ID: "n1", After: "a", Number: 7, Folds: 1},
		{Kind: "insert", ID: "n2", After: "", Number: 8, Folds: 2},
	}
	for _, L := range edits {
		for _, R := range edits {
			expLR := refApply(refApply(baseIDs, []Op{L}), []Op{R})
			expRL := refApply(refApply(baseIDs, []Op{R}), []Op{L})
			out, _, _, err := Merge(base, []Op{L}, []Op{R}, nil)
			if err != nil {
				t.Fatalf("L=%+v R=%+v: %v", L, R, err)
			}
			if !slices.Equal(out.OrderLR, expLR) || !slices.Equal(out.OrderRL, expRL) {
				t.Fatalf("L=%+v R=%+v: got LR=%v RL=%v, want LR=%v RL=%v",
					L, R, out.OrderLR, out.OrderRL, expLR, expRL)
			}
			if out.Merged != slices.Equal(expLR, expRL) {
				t.Fatalf("L=%+v R=%+v merged=%v, want %v", L, R, out.Merged, slices.Equal(expLR, expRL))
			}
		}
	}
}
