package cfg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeWS(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// Never touch the real home (~/.passage, ~/.config) from tests.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "contexts"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "aictx.yaml"), []byte("base: base.jsonc\ntarget: "+filepath.Join(dir, "out.jsonc")+"\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "base.jsonc"), []byte(`{
  // comment
  "model": "litellm/economy",
  "provider": {"litellm": {"options": {"baseURL": "http://localhost:4000/v1", "apiKey": "{file:x}"}}},
  "mcp": {"playwright": {"enabled": true, "type": "local"}},
  "keep": {"a": 1},
}`), 0o644))
	key := filepath.Join(dir, "key")
	must(os.WriteFile(key, []byte("sk-test"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "contexts", "local.yaml"), []byte(
		"description: local\nprovider:\n  litellm:\n    base_url: http://litellm.localhost/v1\n    api_key_file: "+key+"\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "contexts", "remote.yaml"), []byte(
		"description: remote\nprovider:\n  litellm:\n    base_url: https://remote.example/v1\nmcp:\n  playwright: disable\noverrides:\n  keep: null\n  model: litellm/expert\n"), 0o644))
	return dir
}

func TestBuildMergesContext(t *testing.T) {
	ws, err := Load(writeWS(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := ws.Build("remote")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{`"baseURL": "https://remote.example/v1"`, `"enabled": false`, `"model": "litellm/expert"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in:\n%s", want, s)
		}
	}
	if strings.Contains(s, `"keep"`) {
		t.Errorf("null override should delete key:\n%s", s)
	}
	if !IsGenerated(out) {
		t.Error("output should carry the generated header")
	}
}

func TestBuildUnknownContext(t *testing.T) {
	ws, _ := Load(writeWS(t))
	if _, err := ws.Build("nope"); err == nil {
		t.Fatal("want error for unknown context")
	}
}

func TestValidateKeyMode(t *testing.T) {
	dir := writeWS(t)
	ws, _ := Load(dir)
	ws.Offline = true
	if issues := ws.Validate("local"); len(issues) != 0 {
		t.Fatalf("local should be valid, got %v", issues)
	}
	bad := filepath.Join(dir, "badkey")
	os.WriteFile(bad, []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "contexts", "bad.yaml"), []byte(
		"description: bad\nprovider:\n  litellm:\n    base_url: http://x\n    api_key_file: "+bad+"\n"), 0o644)
	ws, _ = Load(dir)
	issues := ws.Validate("bad")
	if len(issues) != 1 || !strings.Contains(issues[0], "mode 644") {
		t.Fatalf("want mode problem, got %v", issues)
	}
}

func TestApplyWritesAndBacksUp(t *testing.T) {
	dir := writeWS(t)
	ws, _ := Load(dir)
	ws.Offline = true
	target := filepath.Join(dir, "out.jsonc")
	os.WriteFile(target, []byte("{\"hand\": true}\n"), 0o644)

	if _, err := Apply(ws, "local", ApplyOpts{}); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("hand-written target needs takeover, got %v", err)
	}
	res, err := Apply(ws, "local", ApplyOpts{TakeOver: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Backup == "" {
		t.Fatalf("want change and backup, got %+v", res)
	}
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatal("backup missing")
	}
	got, _ := os.ReadFile(target)
	if !IsGenerated(got) {
		t.Fatal("target should now be generated")
	}
	again, _ := Apply(ws, "local", ApplyOpts{})
	if again.Changed {
		t.Fatal("second apply should be a no-op")
	}
}

func TestApplyTakesOverSymlinkOnlyWhenAllowed(t *testing.T) {
	dir := writeWS(t)
	ws, _ := Load(dir)
	ws.Offline = true
	real := filepath.Join(dir, "real.jsonc")
	os.WriteFile(real, []byte("{}\n"), 0o644)
	target := filepath.Join(dir, "out.jsonc")
	os.Symlink(real, target)

	if _, err := Apply(ws, "local", ApplyOpts{}); !errors.Is(err, ErrUnmanaged) {
		t.Fatalf("want ErrUnmanaged, got %v", err)
	}
	if _, err := Apply(ws, "local", ApplyOpts{DryRun: true}); err != nil {
		t.Fatalf("dry run on symlink should report, not refuse: %v", err)
	}
	if _, err := Apply(ws, "local", ApplyOpts{TakeOver: true}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(target)
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("symlink should be replaced")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	dir := writeWS(t)
	ws, _ := Load(dir)
	ws.Offline = true
	target := filepath.Join(dir, "out.jsonc")
	res, err := Apply(ws, "local", ApplyOpts{DryRun: true})
	if err != nil || !res.Changed {
		t.Fatalf("dry run: %v %+v", err, res)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("dry run must not create target")
	}
}

func TestParseJSONC(t *testing.T) {
	v, err := ParseJSONC([]byte(`{"a": "http://x//y", /* c */ "b": [1,2,],}`))
	if err != nil {
		t.Fatal(err)
	}
	if v["a"] != "http://x//y" {
		t.Fatalf("string with // mangled: %v", v["a"])
	}
}
