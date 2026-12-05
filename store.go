package catalog

import (
	"errors"
	"sync"
)

var (
	ErrNoVersion         = errors.New("no version seeded")
	ErrUnknownGeneration = errors.New("unknown generation")
	ErrBranchBase        = errors.New("branches missing or based on different generations")
)

// Branch records edits made on top of a publication version.
type Branch struct {
	Name string `json:"name"`
	Base int    `json:"base"`
	Ops  []Op   `json:"ops"`
}

// Resolved is a bookmark resolution result.
type Resolved struct {
	Page  string `json:"page"`
	Index int    `json:"index"`
	Gen   int    `json:"gen"`
	Ok    bool   `json:"ok"`
}

// Store holds the current version, immutable per-generation history, the
// committed paper expansions, bookmarks and branches.
type Store struct {
	mu        sync.RWMutex
	cur       *Version
	history   map[int][]Page
	papers    map[int][]Panel
	bookmarks map[string]*Bookmark
	branches  map[string]*Branch
}

func NewStore() *Store {
	return &Store{
		history:   map[int][]Page{},
		papers:    map[int][]Panel{},
		bookmarks: map[string]*Bookmark{},
		branches:  map[string]*Branch{},
	}
}

// Seed starts the document at generation 1.
func (s *Store) Seed(pages []Page) (int, error) {
	if err := ValidatePages(pages); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur = NewVersion(1, append([]Page(nil), pages...))
	s.history = map[int][]Page{}
	s.papers = map[int][]Panel{}
	return 1, nil
}

// Generation returns the current generation (0 when empty).
func (s *Store) Generation() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cur == nil {
		return 0
	}
	return s.cur.Generation
}

// mutate applies fn to the current version; on success the previous
// sequence is snapshotted into history and the generation advances.
func (s *Store) mutate(fn func(*Version) bool) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		return 0, false
	}
	snapshot := append([]Page(nil), s.cur.Pages...)
	if !fn(s.cur) {
		return s.cur.Generation, false
	}
	s.history[s.cur.Generation] = snapshot
	s.cur.Generation++
	return s.cur.Generation, true
}

// Apply runs one edit op against the current version.
func (s *Store) Apply(op Op) (int, bool) {
	return s.mutate(func(v *Version) bool {
		switch op.Kind {
		case "insert":
			if op.ID == "" {
				return false
			}
			p := Page{ID: op.ID, Number: op.Number, Folds: op.Folds}
			if p.Folds < 1 {
				p.Folds = 1
			}
			return v.Insert(op.After, p)
		case "delete":
			return v.Delete(op.ID)
		case "move":
			c := op.Count
			if c < 1 {
				c = 1
			}
			return v.MoveBlock(op.ID, c, op.Before)
		case "renumber":
			v.Renumber()
			return true
		}
		return false
	})
}

func (s *Store) pagesAtLocked(gen int) ([]Page, bool) {
	if s.cur != nil && gen == s.cur.Generation {
		return s.cur.Pages, true
	}
	p, ok := s.history[gen]
	return p, ok
}

// PagesAt returns a copy of the page sequence at generation gen.
func (s *Store) PagesAt(gen int) ([]Page, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pagesAtLocked(gen)
	if !ok {
		return nil, false
	}
	return append([]Page(nil), p...), true
}

// LookupNumber is the page-number reverse lookup on the current version.
func (s *Store) LookupNumber(n int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		return nil
	}
	return s.cur.LookupNumber(n)
}

// AddBookmark binds a bookmark to the current generation.
func (s *Store) AddBookmark(b Bookmark) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil || b.ID == "" {
		return false
	}
	if b.Bias != BiasRight {
		b.Bias = BiasLeft
	}
	b.Generation = s.cur.Generation
	s.bookmarks[b.ID] = &b
	return true
}

// SetBias switches a bookmark's fall direction.
func (s *Store) SetBias(id string, bias Bias) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	bm, ok := s.bookmarks[id]
	if !ok {
		return false
	}
	bm.Bias = bias
	return true
}

// ResolveBookmark resolves a bookmark at generation gen (<= 0 means
// current). Anchors win; with both anchors deleted it falls to the
// nearest still-existing page around the bound-generation position, in
// the bias direction.
func (s *Store) ResolveBookmark(id string, gen int) Resolved {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bm, ok := s.bookmarks[id]
	if !ok || s.cur == nil {
		return Resolved{}
	}
	if gen <= 0 {
		gen = s.cur.Generation
	}
	pages, ok := s.pagesAtLocked(gen)
	if !ok {
		return Resolved{}
	}
	if pid, idx, ok := bm.ResolveIn(pages); ok {
		return Resolved{Page: pid, Index: idx, Gen: gen, Ok: true}
	}
	base, ok := s.pagesAtLocked(bm.Generation)
	if !ok {
		return Resolved{}
	}
	exists := make(map[string]bool, len(pages))
	for _, p := range pages {
		exists[p.ID] = true
	}
	li, ri := -1, -1
	for i, p := range base {
		if p.ID == bm.Left {
			li = i
		}
		if p.ID == bm.Right {
			ri = i
		}
	}
	try := func(pid string) (Resolved, bool) {
		if !exists[pid] {
			return Resolved{}, false
		}
		idx := -1
		for i, p := range pages {
			if p.ID == pid {
				idx = i
				break
			}
		}
		return Resolved{Page: pid, Index: idx, Gen: gen, Ok: true}, true
	}
	leftScan := func() (Resolved, bool) {
		for i := li - 1; i >= 0; i-- {
			if r, ok := try(base[i].ID); ok {
				return r, true
			}
		}
		return Resolved{}, false
	}
	rightScan := func() (Resolved, bool) {
		for i := ri + 1; ri >= 0 && i < len(base); i++ {
			if r, ok := try(base[i].ID); ok {
				return r, true
			}
		}
		return Resolved{}, false
	}
	if bm.Bias == BiasRight {
		if r, ok := rightScan(); ok {
			return r
		}
		if r, ok := leftScan(); ok {
			return r
		}
	} else {
		if r, ok := leftScan(); ok {
			return r
		}
		if r, ok := rightScan(); ok {
			return r
		}
	}
	return Resolved{}
}

// CreateBranch opens a branch on the current generation.
func (s *Store) CreateBranch(name string) (Branch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil || name == "" {
		return Branch{}, false
	}
	b := &Branch{Name: name, Base: s.cur.Generation}
	s.branches[name] = b
	return *b, true
}

// BranchOp appends an edit to a branch.
func (s *Store) BranchOp(name string, op Op) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.branches[name]
	if !ok {
		return false
	}
	b.Ops = append(b.Ops, op)
	return true
}

func (s *Store) bookmarkListLocked() []Bookmark {
	bms := make([]Bookmark, 0, len(s.bookmarks))
	for _, b := range s.bookmarks {
		bms = append(bms, *b)
	}
	return bms
}

// commitLocked atomically saves both editions' computed results: the
// merged screen sequence becomes the new generation and its paper
// expansion is stored alongside, all under one lock.
func (s *Store) commitLocked(pages []Page, paper []Panel) {
	s.history[s.cur.Generation] = append([]Page(nil), s.cur.Pages...)
	gen := s.cur.Generation + 1
	s.cur = NewVersion(gen, append([]Page(nil), pages...))
	s.papers[gen] = paper
}

// MergeAndCommit merges left/right ops based on generation baseGen and,
// only when the merge auto-resolves, atomically commits both editions.
// On conflict or error nothing is saved.
func (s *Store) MergeAndCommit(baseGen int, left, right []Op) (*MergeOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		return nil, ErrNoVersion
	}
	base, ok := s.pagesAtLocked(baseGen)
	if !ok {
		return nil, ErrUnknownGeneration
	}
	outcome, merged, paper, err := Merge(base, left, right, s.bookmarkListLocked())
	if err != nil {
		return outcome, err
	}
	if outcome.Merged {
		s.commitLocked(merged, paper)
		outcome.Generation = s.cur.Generation
	}
	return outcome, nil
}

// MergeBranches merges two named branches (same base required).
func (s *Store) MergeBranches(left, right string) (*MergeOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		return nil, ErrNoVersion
	}
	l, okL := s.branches[left]
	r, okR := s.branches[right]
	if !okL || !okR || l.Base != r.Base {
		return nil, ErrBranchBase
	}
	base, ok := s.pagesAtLocked(l.Base)
	if !ok {
		return nil, ErrUnknownGeneration
	}
	outcome, merged, paper, err := Merge(base, l.Ops, r.Ops, s.bookmarkListLocked())
	if err != nil {
		return outcome, err
	}
	if outcome.Merged {
		s.commitLocked(merged, paper)
		outcome.Generation = s.cur.Generation
	}
	return outcome, nil
}

// PaperAt returns the committed paper expansion for generation gen.
func (s *Store) PaperAt(gen int) ([]Panel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.papers[gen]
	return p, ok
}

// RankDebug reports the rank range updated by the last mutation.
func (s *Store) RankDebug() (lo, hi, count int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cur == nil {
		return 0, -1, 0
	}
	return s.cur.LastLo, s.cur.LastHi, s.cur.LastCount
}
