package cfg

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// TokenPath is where the lite access token of a context is written (one file per
// context, mode 600). opencode reads it via {file:...}.
func TokenPath(context string) string {
	return Expand("~/.passage/aictx/" + context + ".token")
}

// LiteRoot is the proxy root that `lite --base-url` expects for a provider base URL.
func LiteRoot(baseURL string) string { return proxyRoot(baseURL) }

// proxyRoot turns a provider base URL (http://host/v1) into the proxy root for `lite --base-url`.
func proxyRoot(baseURL string) string {
	return strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1")
}

// NeedsLiteToken reports whether any provider in the context uses auth: lite.
func (c Context) NeedsLiteToken() bool {
	for _, p := range c.Provider {
		if p.Auth == "lite" {
			return true
		}
	}
	return false
}

// RefreshToken asks `lite` for a valid access token and writes it to TokenPath.
// `lite auth print-token` renews an expired refresh-token session by itself. If that
// fails, the user has to run `aictx login` once.
// ErrNotLoggedIn means lite has no usable session for the server. The picker and
// `switch` respond by running the browser login.
var ErrNotLoggedIn = errors.New("not logged in")

// NotLoggedIn reports whether err means the context needs `aictx login`.
func NotLoggedIn(err error) bool { return errors.Is(err, ErrNotLoggedIn) }

// CheckToken verifies the stored token with the server without refreshing it.
func CheckToken(context, baseURL, tokenPath string) error {
	if _, err := FetchModels(baseURL, tokenPath); err != nil {
		if NotLoggedIn(err) {
			return fmt.Errorf("token is no longer valid: run `aictx login %s`: %w", context, err)
		}
		return fmt.Errorf("cannot check token: %w", err)
	}
	return nil
}

func RefreshToken(context, baseURL string) error {
	// Fast path: the stored token still works, so skip `lite` (about 3s per call).
	if _, err := FetchModels(baseURL, TokenPath(context)); err == nil {
		return nil
	}
	if _, err := exec.LookPath("lite"); err != nil {
		return errors.New("lite CLI not found on PATH: install it, then run `aictx login " + context + "`")
	}
	cmd := LiteCommand(context, "--base-url", proxyRoot(baseURL), "auth", "print-token")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		// lite could not mint a token, but the last one may still be valid: keep it.
		if _, ferr := FetchModels(baseURL, TokenPath(context)); ferr == nil {
			return nil
		}
		return fmt.Errorf("%w to %s: run `aictx login %s`", ErrNotLoggedIn, proxyRoot(baseURL), context)
	}
	tok := strings.TrimSpace(out.String())
	if tok == "" {
		return errors.New("lite returned an empty token: run `aictx login " + context + "`")
	}
	path := TokenPath(context)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok), 0o600); err != nil {
		return err
	}
	// lite may return a cached token without checking it. Accept only a token
	// the server accepts; otherwise preserve the previous file and require login.
	if err := CheckToken(context, baseURL, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// LiteHome is a per-context home for lite. lite keeps exactly one session in
// ~/.litellm/token.json, so sharing it would make every login evict the other
// context's session. Each context gets its own.
func LiteHome(context string) string {
	return Expand("~/.local/share/aictx/lite/" + context)
}

// LiteCommand runs lite with the context's own session store.
func LiteCommand(context string, args ...string) *exec.Cmd {
	home := LiteHome(context)
	_ = os.MkdirAll(filepath.Join(home, ".litellm"), 0o700)
	cmd := exec.Command("lite", args...)
	// Keep the XDG config path on the real user config: xdg-open reads the default
	// browser from there, and with HOME overridden it would fall back to the distro
	// defaults (Firefox on Ubuntu).
	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" {
		xdgConfig = Expand("~/.config")
	}
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+xdgConfig)
	return cmd
}

// RefreshLiteTokens refreshes the token for every lite-token provider in a context.
func (w *Workspace) RefreshLiteTokens(name string) error {
	c := w.Contexts[name]
	for _, p := range c.Provider {
		if p.Auth == "lite" {
			if err := RefreshToken(name, p.BaseURL); err != nil {
				return err
			}
		}
	}
	return nil
}
