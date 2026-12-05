package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// testClient drives the handler entirely in-process: requests are built
// with httptest.NewRequest and served directly, no sockets involved.
type testClient struct {
	h http.Handler
}

func newTestClient() *testClient {
	return &testClient{h: NewHandler()}
}

func (c *testClient) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			rdr = bytes.NewReader(b)
		default:
			var buf bytes.Buffer
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
			rdr = &buf
		}
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (c *testClient) post(t *testing.T, path string, body any) (int, []byte) {
	t.Helper()
	return c.do(t, http.MethodPost, path, body)
}

func (c *testClient) get(t *testing.T, path string, out any) {
	t.Helper()
	code, data := c.do(t, http.MethodGet, path, nil)
	if code != http.StatusOK {
		t.Fatalf("GET %s: status %d: %s", path, code, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

func (c *testClient) seed(t *testing.T, pages [][]any) {
	t.Helper()
	code, data := c.post(t, "/seed", map[string]any{"pages": pages})
	if code != http.StatusOK {
		t.Fatalf("seed failed: %d %s", code, data)
	}
}

// Bookmark lifecycle over HTTP: dual anchors, anchor deletion fallback by
// bias, bias switching, and historical queries across generations.
func TestBookmarkAnchorsBiasAndHistory(t *testing.T) {
	c := newTestClient()

	c.seed(t, [][]any{
		{"a", 1, 1}, {"b", 2, 1}, {"c", 3, 1}, {"d", 4, 1}, {"e", 5, 1},
	}) // gen 1
	c.post(t, "/bookmarks", map[string]any{"id": "bm", "left": "b", "right": "d", "bias": "left"})

	resolve := func(gen string) Resolved {
		var r Resolved
		c.get(t, "/bookmarks/bm/position?gen="+gen, &r)
		return r
	}

	if r := resolve(""); !r.Ok || r.Page != "b" {
		t.Fatalf("gen1: want anchor b, got %+v", r)
	}

	c.post(t, "/op", map[string]any{"kind": "delete", "id": "b"}) // gen 2
	if r := resolve(""); !r.Ok || r.Page != "d" {
		t.Fatalf("gen2: left anchor gone, want fallback to right anchor d, got %+v", r)
	}

	c.post(t, "/op", map[string]any{"kind": "delete", "id": "d"}) // gen 3
	if r := resolve(""); !r.Ok || r.Page != "a" {
		t.Fatalf("gen3: both anchors gone, bias left, want nearest surviving page a, got %+v", r)
	}

	// Historical query: the bookmark still resolves to b at generation 1.
	if r := resolve("1"); !r.Ok || r.Page != "b" || r.Gen != 1 {
		t.Fatalf("history gen1: want b@gen1, got %+v", r)
	}
	if r := resolve("2"); !r.Ok || r.Page != "d" {
		t.Fatalf("history gen2: want d, got %+v", r)
	}

	// Switch bias: now falls to the nearest surviving page on the right.
	c.post(t, "/bookmarks/bm/bias", map[string]any{"bias": "right"})
	if r := resolve(""); !r.Ok || r.Page != "e" {
		t.Fatalf("gen3 bias right: want e, got %+v", r)
	}
	// History re-queried under the new bias: right anchor wins at gen 1.
	if r := resolve("1"); !r.Ok || r.Page != "d" {
		t.Fatalf("history gen1 bias right: want d, got %+v", r)
	}
}

// Duplicate natural numbers: reverse lookup returns every carrier, and a
// renumber rebuilds the assignment and the index.
func TestRenumberRebuild(t *testing.T) {
	c := newTestClient()

	c.seed(t, [][]any{
		{"x", 5, 1}, {"y", 5, 1}, {"z", 0, 1}, {"w", 9, 1},
	})

	lookup := func(n int) []string {
		var r struct {
			Pages []string `json:"pages"`
		}
		c.get(t, fmt.Sprintf("/lookup?number=%d", n), &r)
		return r.Pages
	}

	if got := lookup(5); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("lookup 5: want [x y], got %v", got)
	}
	if got := lookup(9); len(got) != 1 || got[0] != "w" {
		t.Fatalf("lookup 9: want [w], got %v", got)
	}

	c.post(t, "/renumber", map[string]any{})
	if got := lookup(5); len(got) != 0 {
		t.Fatalf("after renumber lookup 5: want [], got %v", got)
	}
	if got := lookup(2); len(got) != 1 || got[0] != "y" {
		t.Fatalf("after renumber lookup 2: want [y], got %v", got)
	}
	if got := lookup(3); len(got) != 1 || got[0] != "w" {
		t.Fatalf("after renumber lookup 3: want [w], got %v", got)
	}
}
