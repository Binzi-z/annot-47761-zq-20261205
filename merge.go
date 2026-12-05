package catalog

import "slices"

// Op is one branch edit. Kinds: "insert" (ID, After, Number, Folds),
// "delete" (ID), "move" (ID, Count, Before), "renumber".
type Op struct {
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Number int    `json:"number,omitempty"`
	Folds  int    `json:"folds,omitempty"`
	Count  int    `json:"count,omitempty"`
}

// ApplyOps applies ops to base and returns the resulting sequence. All
// references are by original page identity: an insert of an existing ID
// re-inserts (replaces) that page, and ops naming unknown pages are
// skipped.
func ApplyOps(base []Page, ops []Op) []Page {
	v := NewVersion(0, append([]Page(nil), base...))
	ApplyOpsInPlace(v, ops)
	return v.Pages
}

// ApplyOpsInPlace applies ops to an existing version.
func ApplyOpsInPlace(v *Version, ops []Op) {
	for _, op := range ops {
		switch op.Kind {
		case "insert":
			p := Page{ID: op.ID, Number: op.Number, Folds: op.Folds}
			if p.Folds < 1 {
				p.Folds = 1
			}
			if v.Index(op.ID) >= 0 {
				v.Delete(op.ID)
			}
			v.Insert(op.After, p)
		case "delete":
			v.Delete(op.ID)
		case "move":
			c := op.Count
			if c < 1 {
				c = 1
			}
			v.MoveBlock(op.ID, c, op.Before)
		case "renumber":
			v.Renumber()
		}
	}
}

// Changeset is a branch's edits normalized by original page identity.
type Changeset struct {
	Deleted  []string `json:"deleted,omitempty"`
	Inserted []string `json:"inserted,omitempty"`
	Moved    []string `json:"moved,omitempty"`
}

// Summarize normalizes the difference between base and result by original
// page identity: which base pages were deleted, which pages were
// inserted, and which surviving base pages changed position.
func Summarize(base, result []Page) Changeset {
	baseIdx := make(map[string]int, len(base))
	for i, p := range base {
		baseIdx[p.ID] = i
	}
	resIdx := make(map[string]int, len(result))
	for i, p := range result {
		resIdx[p.ID] = i
	}
	var cs Changeset
	for _, p := range base {
		if _, ok := resIdx[p.ID]; !ok {
			cs.Deleted = append(cs.Deleted, p.ID)
		}
	}
	for i, p := range result {
		bi, ok := baseIdx[p.ID]
		if !ok {
			cs.Inserted = append(cs.Inserted, p.ID)
			continue
		}
		if bi != i {
			cs.Moved = append(cs.Moved, p.ID)
		}
	}
	return cs
}

// BookmarkConflict describes the shortest bookmark disrupted by a failed
// merge: it resolves to a different page, or its page lands on a
// different fold sheet, between the two application orders.
type BookmarkConflict struct {
	ID      string `json:"id"`
	Span    int    `json:"span"`
	PageLR  string `json:"pageLR"`
	PageRL  string `json:"pageRL"`
	SheetLR int    `json:"sheetLR"`
	SheetRL int    `json:"sheetRL"`
}

// MergeOutcome reports a merge. On success Merged is true and Generation
// names the committed version. On conflict both actual page orders (and
// both paper expansions) are returned together with the shortest
// disrupted bookmark.
type MergeOutcome struct {
	Merged     bool              `json:"merged"`
	Generation int               `json:"generation,omitempty"`
	OrderLR    []string          `json:"orderLR"`
	OrderRL    []string          `json:"orderRL"`
	Left       Changeset         `json:"left"`
	Right      Changeset         `json:"right"`
	Conflict   *BookmarkConflict `json:"conflict,omitempty"`
	PaperLR    []Panel           `json:"paperLR,omitempty"`
	PaperRL    []Panel           `json:"paperRL,omitempty"`
}

func pageIDs(pages []Page) []string {
	ids := make([]string, len(pages))
	for i, p := range pages {
		ids[i] = p.ID
	}
	return ids
}

// Merge combines two branches based on the same publication version.
// Changes are normalized by original page identity, then both application
// orders (left-then-right and right-then-left) are expanded for both
// editions (screen sequence and paper layout). Only when both orders
// agree on both editions does it auto-merge, returning the merged pages
// and paper expansion for the caller to commit atomically; otherwise it
// reports the shortest disrupted bookmark and both actual page orders.
func Merge(base []Page, left, right []Op, bms []Bookmark) (outcome *MergeOutcome, merged []Page, paper []Panel, err error) {
	if err := ValidatePages(base); err != nil {
		return nil, nil, nil, err
	}
	leftOnly := ApplyOps(base, left)
	rightOnly := ApplyOps(base, right)
	lr := ApplyOps(leftOnly, right)
	rl := ApplyOps(rightOnly, left)
	paperLR, err := ExpandPaper(lr)
	if err != nil {
		return nil, nil, nil, err
	}
	paperRL, err := ExpandPaper(rl)
	if err != nil {
		return nil, nil, nil, err
	}
	out := &MergeOutcome{
		OrderLR: pageIDs(lr),
		OrderRL: pageIDs(rl),
		Left:    Summarize(base, leftOnly),
		Right:   Summarize(base, rightOnly),
	}
	if slices.Equal(out.OrderLR, out.OrderRL) && slices.Equal(paperLR, paperRL) {
		out.Merged = true
		return out, lr, paperLR, nil
	}
	out.PaperLR = paperLR
	out.PaperRL = paperRL
	out.Conflict = shortestDisruptedBookmark(bms, lr, rl, paperLR, paperRL)
	return out, nil, nil, nil
}

func firstPanel(paper []Panel) map[string]Panel {
	m := make(map[string]Panel, len(paper))
	for _, pn := range paper {
		if pn.Page == "" {
			continue
		}
		if _, ok := m[pn.Page]; !ok {
			m[pn.Page] = pn
		}
	}
	return m
}

func indexMap(pages []Page) map[string]int {
	m := make(map[string]int, len(pages))
	for i, p := range pages {
		m[p.ID] = i
	}
	return m
}

// shortestDisruptedBookmark finds bookmarks whose resolved page or fold
// sheet differs between the two orders and returns the one with the
// smallest anchor span.
func shortestDisruptedBookmark(bms []Bookmark, lr, rl []Page, paperLR, paperRL []Panel) *BookmarkConflict {
	fpL, fpR := firstPanel(paperLR), firstPanel(paperRL)
	idxLR := indexMap(lr)
	var best *BookmarkConflict
	for i := range bms {
		bm := &bms[i]
		pL, _, okL := bm.ResolveIn(lr)
		pR, _, okR := bm.ResolveIn(rl)
		if !okL || !okR {
			continue
		}
		sL, sR := fpL[pL], fpR[pR]
		if pL == pR && sL.Sheet == sR.Sheet && sL.Side == sR.Side {
			continue
		}
		span := 1 << 30
		if l, okL := idxLR[bm.Left]; okL {
			if r, okR := idxLR[bm.Right]; okR {
				span = max(l, r) - min(l, r)
			}
		}
		if best == nil || span < best.Span {
			best = &BookmarkConflict{
				ID: bm.ID, Span: span,
				PageLR: pL, PageRL: pR,
				SheetLR: sL.Sheet, SheetRL: sR.Sheet,
			}
		}
	}
	return best
}
