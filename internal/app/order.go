package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// handleOrder uses one narrow mutation endpoint instead of accepting a whole
// replacement configuration from the browser. The revision and complete
// permutation are checked together under the store's mutation lock.
func (s *server) handleOrder(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Hash   string    `json:"hash"`
		Groups *[]string `json:"groups"`
		Group  string    `json:"group"`
		Sites  *[]string `json:"sites"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		http.Error(w, "invalid order JSON", http.StatusBadRequest)
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return
	}
	if (payload.Groups == nil) == (payload.Sites == nil) ||
		(payload.Groups != nil && payload.Group != "") ||
		(payload.Sites != nil && payload.Group == "") {
		http.Error(w, "specify groups or a category and its sites", http.StatusBadRequest)
		return
	}
	var hash string
	var err error
	if payload.Groups != nil {
		hash, err = s.store.ReorderGroups(payload.Hash, *payload.Groups)
	} else {
		hash, err = s.store.ReorderSites(payload.Hash, payload.Group, *payload.Sites)
	}
	if errors.Is(err, ErrOrderConflict) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "hash": hash})
}
