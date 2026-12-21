package cfg

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tokenServer(t *testing.T, validToken string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+validToken {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"test-model"}]}`)
	}))
	t.Cleanup(server.Close)
	return server
}

func writeToken(t *testing.T, context, token string) string {
	t.Helper()
	path := TokenPath(context)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeLiteScript(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "lite"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func TestCheckTokenRejectsInvalidToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := tokenServer(t, "valid")
	path := writeToken(t, "remote", "expired")

	if err := CheckToken("remote", server.URL, path); !NotLoggedIn(err) {
		t.Fatalf("want login-required error, got %v", err)
	}
}

func TestRefreshTokenRejectsStaleLiteToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := tokenServer(t, "valid")
	writeToken(t, "remote", "expired")
	fakeLiteScript(t, "#!/bin/sh\nprintf '%s\\n' 'expired'\n")

	if err := RefreshToken("remote", server.URL); !NotLoggedIn(err) {
		t.Fatalf("want login-required error, got %v", err)
	}
}

func TestRefreshTokenWritesOnlyServerAcceptedToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := tokenServer(t, "valid")
	path := writeToken(t, "remote", "expired")
	fakeLiteScript(t, "#!/bin/sh\nprintf '%s\\n' 'valid'\n")

	if err := RefreshToken("remote", server.URL); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "valid" {
		t.Fatalf("token = %q, want valid", got)
	}
}

func TestApplyUnchangedContextRefreshesToken(t *testing.T) {
	dir := writeWS(t)
	server := tokenServer(t, "fresh")
	context := "description: remote\nprovider:\n  litellm:\n    base_url: " + server.URL + "\n    auth: lite\n"
	if err := os.WriteFile(filepath.Join(dir, "contexts", "remote.yaml"), []byte(context), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	tokenPath := writeToken(t, "remote", "fresh")
	if _, err := Apply(ws, "remote", ApplyOpts{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("expired"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeLiteScript(t, "#!/bin/sh\nprintf '%s\\n' 'fresh'\n")
	res, err := Apply(ws, "remote", ApplyOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("config should remain unchanged")
	}
	got, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "fresh" {
		t.Fatalf("token = %q, want fresh", got)
	}
}

func TestLiteCommandKeepsRealXDGConfig(t *testing.T) {
	realHome := t.TempDir()
	t.Setenv("HOME", realHome)
	t.Setenv("XDG_CONFIG_HOME", "")
	cmd := LiteCommand("ctx")
	env := map[string]string{}
	for _, kv := range cmd.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	if env["HOME"] != LiteHome("ctx") {
		t.Fatalf("HOME = %q, want per-context %q", env["HOME"], LiteHome("ctx"))
	}
	if want := filepath.Join(realHome, ".config"); env["XDG_CONFIG_HOME"] != want {
		t.Fatalf("XDG_CONFIG_HOME = %q, want %q", env["XDG_CONFIG_HOME"], want)
	}
}
