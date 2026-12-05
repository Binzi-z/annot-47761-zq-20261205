package catalog

import "errors"

var (
	ErrEmptyPageID   = errors.New("page with empty id")
	ErrDuplicatePage = errors.New("duplicate page id")
	ErrBadFolds      = errors.New("page folds must be >= 1")
)

// Panel is one printed panel of the paper edition: one side of one fold
// sheet. Page is empty for endpapers and parity filler blanks.
type Panel struct {
	Sheet  int    `json:"sheet"`
	Side   string `json:"side"` // "recto" (odd) or "verso" (even)
	Page   string `json:"page"`
	Number int    `json:"number"` // printed number, 0 = unnumbered
}

// ValidatePages checks the invariants every edition relies on.
func ValidatePages(pages []Page) error {
	seen := make(map[string]bool, len(pages))
	for _, p := range pages {
		if p.ID == "" {
			return ErrEmptyPageID
		}
		if seen[p.ID] {
			return ErrDuplicatePage
		}
		seen[p.ID] = true
		if p.Folds < 1 {
			return ErrBadFolds
		}
	}
	return nil
}

// ExpandPaper lays the page sequence out on fold sheets under the paper
// edition rules:
//   - front and back endpapers (one unnumbered sheet each);
//   - continuous odd/even rule: a numbered page starts on recto iff its
//     natural number is odd, on verso iff even — a filler blank panel is
//     inserted when the running position disagrees;
//   - a fold-out (Folds > 1) always starts on recto;
//   - the body is padded to a whole sheet before the back endpaper.
func ExpandPaper(pages []Page) ([]Panel, error) {
	if err := ValidatePages(pages); err != nil {
		return nil, err
	}
	panels := make([]Panel, 0, len(pages)+6)
	sheet, pos := 0, 0
	emit := func(id string, num int) {
		side := "recto"
		if pos == 1 {
			side = "verso"
		}
		panels = append(panels, Panel{Sheet: sheet, Side: side, Page: id, Number: num})
		pos++
		if pos == 2 {
			pos = 0
			sheet++
		}
	}
	emit("", 0) // front endpaper
	emit("", 0)
	for _, p := range pages {
		if p.Number != 0 {
			wantRecto := p.Number%2 == 1
			if wantRecto && pos == 1 {
				emit("", 0)
			}
			if !wantRecto && pos == 0 {
				emit("", 0)
			}
		} else if p.Folds > 1 && pos == 1 {
			emit("", 0)
		}
		for f := 0; f < p.Folds; f++ {
			num := 0
			if f == 0 {
				num = p.Number
			}
			emit(p.ID, num)
		}
	}
	if pos == 1 {
		emit("", 0)
	}
	emit("", 0) // back endpaper
	emit("", 0)
	return panels, nil
}
