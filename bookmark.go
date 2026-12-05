package catalog

// Bias selects which side a bookmark falls toward when its anchor is gone.
type Bias string

const (
	BiasLeft  Bias = "left"
	BiasRight Bias = "right"
)

// Bookmark binds a generation plus dual (left/right) anchors. It resolves
// to the anchor on the bias side when present, else the other anchor; the
// store additionally falls back to the nearest still-existing page around
// the bound-generation position when both anchors were deleted.
type Bookmark struct {
	ID         string `json:"id"`
	Generation int    `json:"generation"`
	Left       string `json:"left"`
	Right      string `json:"right"`
	Bias       Bias   `json:"bias"`
}

// ResolveIn resolves the bookmark against a page sequence: bias-side
// anchor first, then the other anchor.
func (b *Bookmark) ResolveIn(pages []Page) (id string, idx int, ok bool) {
	first, second := b.Left, b.Right
	if b.Bias == BiasRight {
		first, second = second, first
	}
	for _, a := range [2]string{first, second} {
		if a == "" {
			continue
		}
		for i, p := range pages {
			if p.ID == a {
				return a, i, true
			}
		}
	}
	return "", -1, false
}
