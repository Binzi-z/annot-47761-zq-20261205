package catalog

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Server exposes the store over HTTP.
type Server struct {
	st *Store
}

// NewHandler builds the HTTP API:
//
//	POST /seed                     {"pages":[[id,number,folds],...]}
//	POST /op                       {"kind":"move","id":"p","count":1,"before":"q"} | insert | delete
//	POST /renumber
//	POST /bookmarks                {"id","left","right","bias"}
//	POST /bookmarks/{id}/bias      {"bias":"right"}
//	GET  /bookmarks/{id}/position?gen=N
//	GET  /lookup?number=N
//	POST /branches                 {"name":"L"}
//	POST /branches/{name}/ops      Op
//	POST /merge-branches           {"left":"L","right":"R"}
//	POST /merge                    merge-foldout fixture shape
//	GET  /paper?gen=N
//	GET  /debug/rank
func NewHandler() http.Handler {
	s := &Server{st: NewStore()}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /seed", s.seed)
	mux.HandleFunc("POST /op", s.op)
	mux.HandleFunc("POST /renumber", s.renumber)
	mux.HandleFunc("POST /bookmarks", s.addBookmark)
	mux.HandleFunc("POST /bookmarks/{id}/bias", s.setBias)
	mux.HandleFunc("GET /bookmarks/{id}/position", s.position)
	mux.HandleFunc("GET /lookup", s.lookup)
	mux.HandleFunc("POST /branches", s.createBranch)
	mux.HandleFunc("POST /branches/{name}/ops", s.branchOp)
	mux.HandleFunc("POST /merge-branches", s.mergeBranches)
	mux.HandleFunc("POST /merge", s.mergeFixture)
	mux.HandleFunc("GET /paper", s.paper)
	mux.HandleFunc("GET /debug/rank", s.rank)
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

var errBadFixture = errors.New("bad fixture shape")

func parsePageTuples(raw [][]json.RawMessage) ([]Page, error) {
	pages := make([]Page, 0, len(raw))
	for _, t := range raw {
		if len(t) != 3 {
			return nil, errBadFixture
		}
		var id string
		var num, folds int
		if err := json.Unmarshal(t[0], &id); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(t[1], &num); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(t[2], &folds); err != nil {
			return nil, err
		}
		pages = append(pages, Page{ID: id, Number: num, Folds: folds})
	}
	return pages, nil
}

// parseFixtureOps parses compact op tuples: ["move",id,before],
// ["delete",id], ["insert",id,folds]. Inserted pages keep their natural
// number from the base when known.
func parseFixtureOps(raw [][]json.RawMessage, base []Page) ([]Op, error) {
	numOf := make(map[string]int, len(base))
	for _, p := range base {
		numOf[p.ID] = p.Number
	}
	var ops []Op
	for _, t := range raw {
		if len(t) == 0 {
			return nil, errBadFixture
		}
		var kind string
		if err := json.Unmarshal(t[0], &kind); err != nil {
			return nil, err
		}
		switch kind {
		case "move":
			if len(t) != 3 {
				return nil, errBadFixture
			}
			var id, before string
			if err := json.Unmarshal(t[1], &id); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(t[2], &before); err != nil {
				return nil, err
			}
			ops = append(ops, Op{Kind: "move", ID: id, Before: before, Count: 1})
		case "delete":
			if len(t) != 2 {
				return nil, errBadFixture
			}
			var id string
			if err := json.Unmarshal(t[1], &id); err != nil {
				return nil, err
			}
			ops = append(ops, Op{Kind: "delete", ID: id})
		case "insert":
			if len(t) != 3 {
				return nil, errBadFixture
			}
			var id string
			var folds int
			if err := json.Unmarshal(t[1], &id); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(t[2], &folds); err != nil {
				return nil, err
			}
			ops = append(ops, Op{Kind: "insert", ID: id, Folds: folds, Number: numOf[id]})
		default:
			return nil, errBadFixture
		}
	}
	return ops, nil
}

func (s *Server) seed(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pages [][]json.RawMessage `json:"pages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	pages, err := parsePageTuples(body.Pages)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	gen, err := s.st.Seed(pages)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"generation": gen})
}

func (s *Server) op(w http.ResponseWriter, r *http.Request) {
	var o Op
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	gen, ok := s.st.Apply(o)
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("op rejected"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"generation": gen})
}

func (s *Server) renumber(w http.ResponseWriter, r *http.Request) {
	gen, ok := s.st.Apply(Op{Kind: "renumber"})
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("renumber rejected"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"generation": gen})
}

func (s *Server) addBookmark(w http.ResponseWriter, r *http.Request) {
	var b Bookmark
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.st.AddBookmark(b) {
		writeErr(w, http.StatusBadRequest, errors.New("bookmark rejected"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"generation": s.st.Generation()})
}

func (s *Server) setBias(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bias Bias `json:"bias"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.st.SetBias(r.PathValue("id"), body.Bias) {
		writeErr(w, http.StatusNotFound, errors.New("unknown bookmark"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) position(w http.ResponseWriter, r *http.Request) {
	gen := 0
	if q := r.URL.Query().Get("gen"); q != "" {
		g, err := strconv.Atoi(q)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		gen = g
	}
	res := s.st.ResolveBookmark(r.PathValue("id"), gen)
	if !res.Ok {
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"pages": s.st.LookupNumber(n)})
}

func (s *Server) createBranch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	b, ok := s.st.CreateBranch(body.Name)
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("branch rejected"))
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) branchOp(w http.ResponseWriter, r *http.Request) {
	var o Op
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.st.BranchOp(r.PathValue("name"), o) {
		writeErr(w, http.StatusNotFound, errors.New("unknown branch"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) mergeBranches(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Left  string `json:"left"`
		Right string `json:"right"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	outcome, err := s.st.MergeBranches(body.Left, body.Right)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

// mergeFixture handles the task/merge-foldout.json shape: base pages, one
// anchor bookmark, and left/right branch op tuples. The merge runs on a
// fresh store seeded from the fixture; when it auto-merges, both
// editions' results are committed atomically.
func (s *Server) mergeFixture(w http.ResponseWriter, r *http.Request) {
	var fx struct {
		Pages  [][]json.RawMessage `json:"pages"`
		Anchor []json.RawMessage   `json:"anchor"`
		Left   [][]json.RawMessage `json:"left"`
		Right  [][]json.RawMessage `json:"right"`
	}
	if err := json.NewDecoder(r.Body).Decode(&fx); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	base, err := parsePageTuples(fx.Pages)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	left, err := parseFixtureOps(fx.Left, base)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	right, err := parseFixtureOps(fx.Right, base)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st := NewStore()
	if _, err := st.Seed(base); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(fx.Anchor) == 3 {
		var l, rr, bias string
		if err := json.Unmarshal(fx.Anchor[0], &l); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := json.Unmarshal(fx.Anchor[1], &rr); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := json.Unmarshal(fx.Anchor[2], &bias); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		st.AddBookmark(Bookmark{ID: "anchor", Left: l, Right: rr, Bias: Bias(bias)})
	}
	outcome, err := st.MergeAndCommit(1, left, right)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) paper(w http.ResponseWriter, r *http.Request) {
	gen, err := strconv.Atoi(r.URL.Query().Get("gen"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, ok := s.st.PaperAt(gen)
	if !ok {
		writeErr(w, http.StatusNotFound, errors.New("no paper expansion for generation"))
		return
	}
	writeJSON(w, http.StatusOK, map[string][]Panel{"panels": p})
}

func (s *Server) rank(w http.ResponseWriter, r *http.Request) {
	lo, hi, count := s.st.RankDebug()
	writeJSON(w, http.StatusOK, map[string]int{"lo": lo, "hi": hi, "count": count})
}
