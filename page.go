// Package catalog implements a print-shop catalog backend: two editions
// (paper / screen) of the same catalog are edited on separate branches,
// then merged. Pages carry reusable natural numbers, bookmarks bind a
// generation plus dual anchors, and the paper edition follows endpaper /
// fold-sheet / continuous odd-even rules.
package catalog

// Page is one catalog page object. Number is the natural (printed) page
// number and is reusable: several pages may carry the same number, and a
// renumber rebuilds the assignment. Folds is how many fold-sheet panels
// the page occupies in the paper edition (>= 1).
type Page struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Folds  int    `json:"folds"`
}

// Version is one generation of the page sequence. It maintains a rank
// index (page ID -> position) that is updated only over the affected
// range on each mutation; the last updated range is exposed via
// LastLo/LastHi/LastCount for verification.
type Version struct {
	Generation int
	Pages      []Page

	rank     map[string]int
	byNumber map[int][]string
	numDirty bool

	LastLo    int
	LastHi    int
	LastCount int
}

// NewVersion builds a version at generation gen over pages (taken as-is).
func NewVersion(gen int, pages []Page) *Version {
	v := &Version{Generation: gen, Pages: pages, rank: make(map[string]int, len(pages))}
	v.rebuildRanks(0, len(pages)-1)
	v.numDirty = true
	return v
}

// rebuildRanks rewrites rank entries for indices [lo, hi] only and
// records the range as the last rank update.
func (v *Version) rebuildRanks(lo, hi int) {
	if lo < 0 {
		lo = 0
	}
	if hi > len(v.Pages)-1 {
		hi = len(v.Pages) - 1
	}
	v.LastLo, v.LastHi = lo, hi
	n := 0
	for i := lo; i <= hi; i++ {
		v.rank[v.Pages[i].ID] = i
		n++
	}
	v.LastCount = n
}

// Index returns the position of id, or -1.
func (v *Version) Index(id string) int {
	if i, ok := v.rank[id]; ok {
		return i
	}
	return -1
}

// Insert places p after the page afterID; an empty afterID appends at the
// end. Fails if p.ID already exists or afterID is unknown.
func (v *Version) Insert(afterID string, p Page) bool {
	if p.ID == "" || v.Index(p.ID) >= 0 {
		return false
	}
	idx := len(v.Pages)
	if afterID != "" {
		ai := v.Index(afterID)
		if ai < 0 {
			return false
		}
		idx = ai + 1
	}
	v.Pages = append(v.Pages, Page{})
	copy(v.Pages[idx+1:], v.Pages[idx:])
	v.Pages[idx] = p
	v.rebuildRanks(idx, len(v.Pages)-1)
	v.numDirty = true
	return true
}

// Delete removes id. Ranks after the gap shift down.
func (v *Version) Delete(id string) bool {
	i := v.Index(id)
	if i < 0 {
		return false
	}
	copy(v.Pages[i:], v.Pages[i+1:])
	v.Pages = v.Pages[:len(v.Pages)-1]
	delete(v.rank, id)
	v.rebuildRanks(i, len(v.Pages)-1)
	v.numDirty = true
	return true
}

// MoveBlock moves the count pages starting at id so the block sits
// immediately before beforeID (empty = end of document). Only ranks in
// the covered interval are rewritten.
func (v *Version) MoveBlock(id string, count int, beforeID string) bool {
	s := v.Index(id)
	if s < 0 || count < 1 || s+count > len(v.Pages) {
		return false
	}
	t := len(v.Pages)
	if beforeID != "" {
		bi := v.Index(beforeID)
		if bi < 0 || (bi >= s && bi < s+count) {
			return false
		}
		t = bi
	}
	block := append([]Page(nil), v.Pages[s:s+count]...)
	rest := make([]Page, 0, len(v.Pages)-count)
	rest = append(rest, v.Pages[:s]...)
	rest = append(rest, v.Pages[s+count:]...)
	nt := t
	if t > s {
		nt = t - count
	}
	out := make([]Page, 0, len(v.Pages))
	out = append(out, rest[:nt]...)
	out = append(out, block...)
	out = append(out, rest[nt:]...)
	v.Pages = out
	lo := min(s, nt)
	hi := max(s+count-1, nt+count-1)
	v.rebuildRanks(lo, hi)
	return true
}

// Renumber rebuilds the natural-number assignment: numbered pages get
// continuous numbers 1..n in sequence order, unnumbered blanks (Number 0)
// keep 0. The reverse index is rebuilt lazily on next lookup.
func (v *Version) Renumber() {
	n := 1
	for i := range v.Pages {
		if v.Pages[i].Number != 0 {
			v.Pages[i].Number = n
			n++
		}
	}
	v.numDirty = true
}

// LookupNumber is the page-number reverse lookup: because natural numbers
// are reusable it returns every page currently carrying number n.
func (v *Version) LookupNumber(n int) []string {
	if v.numDirty {
		v.rebuildNumbers()
	}
	return append([]string(nil), v.byNumber[n]...)
}

func (v *Version) rebuildNumbers() {
	v.byNumber = make(map[int][]string, len(v.Pages))
	for _, p := range v.Pages {
		v.byNumber[p.Number] = append(v.byNumber[p.Number], p.ID)
	}
	v.numDirty = false
}
