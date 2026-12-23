package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/muly/api/db"
)

func TestStandaloneHandlerOwnsRootAndHealth(t *testing.T) {
	h := standaloneHandler(db.NewMemoryStore())
	for _, p := range []string{"/health", "/tx", "/tx/upload", "/api/tx", "/api/sources"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", p, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/tx" {
		t.Errorf("GET / = %d -> %q, want 302 -> /tx", w.Code, w.Header().Get("Location"))
	}
}

func TestOpenStoreDefaultsToMemory(t *testing.T) {
	t.Setenv("STORE", "")
	s, name, closeFn, err := openStore(context.Background())
	if err != nil || name != "memory" {
		t.Fatalf("openStore = %v, %q, %v", s, name, err)
	}
	closeFn()
	if _, ok := s.(*db.MemoryStore); !ok {
		t.Errorf("store type %T, want *db.MemoryStore", s)
	}
	t.Setenv("STORE", "postgres")
	if _, _, _, err := openStore(context.Background()); err == nil {
		t.Error("unknown STORE should fail")
	}
}
