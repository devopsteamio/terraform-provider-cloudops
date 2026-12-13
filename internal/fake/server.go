// Package fake is an in-memory imitation of the Cloud-Ops tenant API for
// provider unit tests. It enforces Bearer auth, assigns UUIDs, and lets each
// resource family register a collection with its own envelope and computed
// fields — enough to exercise full CRUD + import flows without a live tenant.
package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// Token is the API token the fake accepts.
const Token = "cop_0123456789abcdef0123456789abcdef01234567"

// Item is a stored object.
type Item map[string]any

// Collection describes one REST family, e.g. /api/ssh-keys.
type Collection struct {
	// Path is the collection path without trailing slash, e.g. "/api/ssh-keys".
	Path string
	// ListEnvelope wraps list responses: {"<envelope>": [...]}. Empty = bare array.
	ListEnvelope string
	// OnCreate may fill computed fields (fingerprint, status, ...) before storing.
	// The id/tenant_id/created_at/updated_at fields are set by the fake already.
	OnCreate func(item Item)
	// PreUpdate runs on a PUT/PATCH *before* the merge, with the current stored
	// object and the decoded request body. Returning an error rejects the request
	// with 400 and leaves the stored item untouched — the way to model a backend
	// validation guard (e.g. "cannot modify while the instance is transitional").
	PreUpdate func(current Item, patch Item) error
	// OnUpdate may adjust fields after a PUT/PATCH merge.
	OnUpdate func(item Item)
	// OnRead may mutate a copy before returning it (e.g. advance async status).
	OnRead func(item Item)
}

// Server wraps httptest.Server with an in-memory store.
type Server struct {
	*httptest.Server
	mu    sync.Mutex
	mux   *http.ServeMux
	store map[string]map[string]Item // collection path -> id -> item
	colls map[string]*Collection
}

// New starts a fake API. Callers must Close() it.
func New() *Server {
	s := &Server{
		mux:   http.NewServeMux(),
		store: map[string]map[string]Item{},
		colls: map[string]*Collection{},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.route))
	return s
}

// Register adds a collection. Call before making requests.
func (s *Server) Register(c Collection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.colls[c.Path] = &c
	if s.store[c.Path] == nil {
		s.store[c.Path] = map[string]Item{}
	}
}

// Handle installs a custom handler for non-CRUD routes (actions, waiters).
// Custom handlers win over the generic CRUD routing. Auth is still enforced.
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, h)
}

// Seed inserts an item directly (for data-source and import tests). Returns its id.
func (s *Server) Seed(collectionPath string, item Item) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := uuid.NewString()
	if v, ok := item["id"].(string); ok && v != "" {
		id = v
	}
	cp := copyItem(item)
	cp["id"] = id
	if _, ok := cp["tenant_id"]; !ok {
		cp["tenant_id"] = "test-tenant"
	}
	s.store[collectionPath][id] = cp
	return id
}

// Get returns a stored item copy (nil if absent) for test assertions.
func (s *Server) Get(collectionPath, id string) Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.store[collectionPath][id]
	if !ok {
		return nil
	}
	return copyItem(it)
}

// Len reports how many items a collection holds.
func (s *Server) Len(collectionPath string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.store[collectionPath])
}

// Delete removes an item from a collection (no-op if absent). Custom handlers
// modeling asynchronous deletes — where DELETE leaves the row lingering in a
// terminal-pending status and a later poll must make it 404 — use this to drop
// the row once the simulated teardown finishes.
func (s *Server) Delete(collectionPath, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.store[collectionPath], id)
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+Token {
		writeErr(w, http.StatusUnauthorized, "Invalid or expired API token")
		return
	}
	// Custom handlers first.
	if h, pattern := s.mux.Handler(r); pattern != "" {
		h.ServeHTTP(w, r)
		return
	}
	s.crud(w, r)
}

func (s *Server) crud(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := strings.TrimRight(r.URL.Path, "/")
	// Try collection route.
	if c, ok := s.colls[path]; ok {
		switch r.Method {
		case http.MethodGet:
			items := []Item{}
			for _, it := range s.store[c.Path] {
				cp := copyItem(it)
				if c.OnRead != nil {
					c.OnRead(cp)
				}
				items = append(items, cp)
			}
			if c.ListEnvelope != "" {
				writeJSON(w, http.StatusOK, map[string]any{c.ListEnvelope: items})
			} else {
				writeJSON(w, http.StatusOK, items)
			}
			return
		case http.MethodPost:
			var in Item
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			id := uuid.NewString()
			in["id"] = id
			in["tenant_id"] = "test-tenant"
			in["created_at"] = "2026-01-01T00:00:00Z"
			in["updated_at"] = "2026-01-01T00:00:00Z"
			if c.OnCreate != nil {
				c.OnCreate(in)
			}
			s.store[c.Path][id] = in
			writeJSON(w, http.StatusCreated, copyItem(in))
			return
		}
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Try item route: <collection>/<id>.
	idx := strings.LastIndex(path, "/")
	if idx <= 0 {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	collPath, id := path[:idx], path[idx+1:]
	c, ok := s.colls[collPath]
	if !ok {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	item, exists := s.store[collPath][id]
	switch r.Method {
	case http.MethodGet:
		if !exists {
			writeErr(w, http.StatusNotFound, "Not found")
			return
		}
		cp := copyItem(item)
		if c.OnRead != nil {
			c.OnRead(cp)
			s.store[collPath][id] = copyItem(cp)
		}
		writeJSON(w, http.StatusOK, cp)
	case http.MethodPut, http.MethodPatch:
		if !exists {
			writeErr(w, http.StatusNotFound, "Not found")
			return
		}
		var in Item
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if c.PreUpdate != nil {
			// item is the current stored object (pre-merge); reject without
			// mutating it, mirroring a transactional backend rollback.
			if err := c.PreUpdate(item, in); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		for k, v := range in {
			if v == nil {
				continue // API treats null as "not provided" for optional updates
			}
			item[k] = v
		}
		item["updated_at"] = "2026-01-02T00:00:00Z"
		if c.OnUpdate != nil {
			c.OnUpdate(item)
		}
		writeJSON(w, http.StatusOK, copyItem(item))
	case http.MethodDelete:
		if !exists {
			writeErr(w, http.StatusNotFound, "Not found")
			return
		}
		delete(s.store[collPath], id)
		w.WriteHeader(http.StatusNoContent)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func copyItem(in Item) Item {
	out := make(Item, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, detail string) {
	writeJSON(w, code, map[string]string{"detail": detail})
}

// ProviderConfig renders a provider block pointing at this fake, for use in
// acceptance-style tests via terraform-plugin-testing.
func (s *Server) ProviderConfig() string {
	return fmt.Sprintf(`
provider "cloudops" {
  endpoint = %q
  token    = %q
}
`, s.URL, Token)
}
