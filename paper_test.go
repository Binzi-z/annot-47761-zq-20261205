package catalog

import (
	"reflect"
	"testing"
)

func TestExpandPaperOddEvenAndFoldout(t *testing.T) {
	pages := []Page{
		{ID: "A", Number: 1, Folds: 1},
		{ID: "B", Number: 2, Folds: 2}, // fold-out, even number
		{ID: "C", Number: 3, Folds: 1},
	}
	got, err := ExpandPaper(pages)
	if err != nil {
		t.Fatal(err)
	}
	want := []Panel{
		{Sheet: 0, Side: "recto", Page: "", Number: 0}, // front endpaper
		{Sheet: 0, Side: "verso", Page: "", Number: 0},
		{Sheet: 1, Side: "recto", Page: "A", Number: 1},
		{Sheet: 1, Side: "verso", Page: "B", Number: 2}, // even -> verso
		{Sheet: 2, Side: "recto", Page: "B", Number: 0}, // fold continuation
		{Sheet: 2, Side: "verso", Page: "", Number: 0},  // parity filler
		{Sheet: 3, Side: "recto", Page: "C", Number: 3},
		{Sheet: 3, Side: "verso", Page: "", Number: 0}, // pad to whole sheet
		{Sheet: 4, Side: "recto", Page: "", Number: 0}, // back endpaper
		{Sheet: 4, Side: "verso", Page: "", Number: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paper expansion mismatch\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestExpandPaperRejectsBadInput(t *testing.T) {
	if _, err := ExpandPaper([]Page{{ID: "x", Number: 1, Folds: 0}}); err != ErrBadFolds {
		t.Fatalf("want ErrBadFolds, got %v", err)
	}
	dup := []Page{{ID: "x", Folds: 1}, {ID: "x", Folds: 1}}
	if _, err := ExpandPaper(dup); err != ErrDuplicatePage {
		t.Fatalf("want ErrDuplicatePage, got %v", err)
	}
}
