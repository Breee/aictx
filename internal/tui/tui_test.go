package tui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/aictx/internal/cfg"
)

func TestInitChecksToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tokenPath := cfg.TokenPath("corewire")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("expired"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "expired", http.StatusUnauthorized)
	}))
	defer server.Close()
	ws := &cfg.Workspace{
		Names: []string{"corewire"},
		Contexts: map[string]cfg.Context{"corewire": {Provider: map[string]cfg.Provider{
			"litellm": {BaseURL: server.URL, Auth: "lite"},
		}}},
	}
	msg := newModel(ws).Init()()
	checked, ok := msg.(tokenChecked)
	if !ok || !cfg.NotLoggedIn(checked.err) {
		t.Fatalf("want invalid-token result, got %#v (error: %v)", msg, checked.err)
	}
}

func TestViewShowsInvalidTokenAndRefreshAction(t *testing.T) {
	m := model{
		ws: &cfg.Workspace{
			Names: []string{"corewire"},
			Contexts: map[string]cfg.Context{"corewire": {Provider: map[string]cfg.Provider{
				"litellm": {Auth: "lite"},
			}}},
		},
		issues:   map[string][]string{},
		tokenErr: map[string]error{"corewire": fmt.Errorf("expired: %w", cfg.ErrNotLoggedIn)},
	}
	view := fmt.Sprint(m.View())
	for _, want := range []string{"token invalid; enter to log in", "enter switch to corewire"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestApplyRefreshesSelectedActiveContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fresh" {
			http.Error(w, "expired", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"test-model"}]}`)
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "base.jsonc"), []byte(`{"provider":{"litellm":{"options":{}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := &cfg.Workspace{
		Dir:   dir,
		Root:  cfg.Root{Base: "base.jsonc", Target: dir + "/out.jsonc"},
		Names: []string{"corewire"},
		Contexts: map[string]cfg.Context{"corewire": {Provider: map[string]cfg.Provider{
			"litellm": {BaseURL: server.URL, Auth: "lite"},
		}}},
	}
	tokenPath := cfg.TokenPath("corewire")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("expired"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	lite := "#!/bin/sh\nprintf '%s\\n' 'fresh'\n"
	if err := os.WriteFile(filepath.Join(bin, "lite"), []byte(lite), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	m := newModel(ws)
	m.active = "corewire"
	next, cmd := m.applyCmd(false)
	got := next.(model)
	if !got.quitting || got.result == "" || got.tokenErr["corewire"] != nil {
		t.Fatalf("apply did not complete a valid same-context refresh: %#v", got)
	}
	if cmd == nil {
		t.Fatal("successful apply should quit")
	}
}
