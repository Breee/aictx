package cfg

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ApplyOpts controls how the generated config is written.
type ApplyOpts struct {
	DryRun bool
	// TakeOver lets aictx replace a target it does not manage yet (a symlink or a
	// hand-written file). The old content is backed up once.
	TakeOver bool
}

// ApplyResult describes what Apply did or would do.
type ApplyResult struct {
	Target  string
	Changed bool
	Diff    string
	Backup  string
}

// ErrUnmanaged is returned when the target exists but was not written by aictx and TakeOver is off.
var ErrUnmanaged = errors.New("opencode config is not managed by aictx yet")

// TakeOverPrompt explains what taking over the target means, for a one-time confirmation.
func (w *Workspace) TakeOverPrompt() string {
	target := Expand(w.Root.Target)
	what := "a hand-written file"
	if link, err := os.Readlink(target); err == nil {
		what = "a symlink to " + link + " (that file is left untouched)"
	}
	return fmt.Sprintf("%s is %s, not managed by aictx.\naictx will replace it with a generated file. Backup: %s.aictx.bak", target, what, target)
}

// Managed reports whether the target is missing or a regular file written by aictx.
func (w *Workspace) Managed() bool {
	target := Expand(w.Root.Target)
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(target)
	return err == nil && (len(b) == 0 || IsGenerated(b))
}

// Apply builds the context and writes it to the target path.
// The target is never edited in place: the file is replaced atomically.
func Apply(ws *Workspace, name string, opts ApplyOpts) (ApplyResult, error) {
	w := ws
	target := Expand(w.Root.Target)
	res := ApplyResult{Target: target}

	info, lerr := os.Lstat(target)
	managed := w.Managed()
	if !opts.DryRun {
		if !managed && !opts.TakeOver {
			return res, ErrUnmanaged
		}
		// Refresh before building: an expired token must not make Build omit the
		// server's model list. This also runs when the selected context is active.
		if c, ok := w.Contexts[name]; ok && c.NeedsLiteToken() {
			if err := w.RefreshLiteTokens(name); err != nil {
				return res, err
			}
		}
	}
	gen, err := w.Build(name)
	if err != nil {
		return ApplyResult{}, err
	}
	current, _ := os.ReadFile(target)
	res.Diff = LineDiff(string(current), string(gen))
	res.Changed = string(current) != string(gen)
	if opts.DryRun || !res.Changed {
		return res, nil
	}

	if !managed && len(current) > 0 {
		res.Backup = target + ".aictx.bak"
		if _, err := os.Stat(res.Backup); err == nil {
			// Never overwrite an earlier backup.
			res.Backup = fmt.Sprintf("%s.aictx.bak.%d", target, time.Now().Unix())
		}
		if err := os.WriteFile(res.Backup, current, 0o600); err != nil {
			return res, fmt.Errorf("backup: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return res, err
	}
	if lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(target); err != nil {
			return res, err
		}
	}
	tmp := target + ".aictx.tmp"
	if err := os.WriteFile(tmp, gen, 0o644); err != nil {
		return res, err
	}
	if err := os.Rename(tmp, target); err != nil {
		return res, err
	}
	return res, nil
}

// LineDiff lists lines removed (-) and added (+). It is a set comparison, not an LCS diff.
func LineDiff(oldText, newText string) string {
	oldSet := map[string]bool{}
	for _, l := range strings.Split(oldText, "\n") {
		oldSet[l] = true
	}
	newSet := map[string]bool{}
	for _, l := range strings.Split(newText, "\n") {
		newSet[l] = true
	}
	var b strings.Builder
	for _, l := range strings.Split(oldText, "\n") {
		if !newSet[l] && strings.TrimSpace(l) != "" {
			b.WriteString("- " + l + "\n")
		}
	}
	for _, l := range strings.Split(newText, "\n") {
		if !oldSet[l] && strings.TrimSpace(l) != "" {
			b.WriteString("+ " + l + "\n")
		}
	}
	return b.String()
}

// Validate returns a list of problems with a context. An empty list means it is usable.
func (w *Workspace) Validate(name string) []string {
	c, ok := w.Contexts[name]
	if !ok {
		return []string{"unknown context"}
	}
	var issues []string
	if len(c.Provider) == 0 && len(c.MCP) == 0 && len(c.Overrides) == 0 {
		issues = append(issues, "context changes nothing")
	}
	for pn, p := range c.Provider {
		if p.Auth == "lite" {
			if _, err := exec.LookPath("lite"); err != nil {
				issues = append(issues, fmt.Sprintf("provider %s: auth lite needs the lite CLI on PATH", pn))
			}
			continue
		}
		if p.BaseURL == "" {
			issues = append(issues, fmt.Sprintf("provider %s: base_url is empty", pn))
		}
		if p.APIKeyFile != "" {
			fi, err := os.Stat(Expand(p.APIKeyFile))
			switch {
			case err != nil:
				issues = append(issues, fmt.Sprintf("provider %s: key file missing: %s", pn, p.APIKeyFile))
			case fi.Mode().Perm() != 0o600:
				issues = append(issues, fmt.Sprintf("provider %s: key file mode %o, want 600", pn, fi.Mode().Perm()))
			}
		}
	}
	for mn, v := range c.MCP {
		if v != "enable" && v != "disable" {
			issues = append(issues, fmt.Sprintf("mcp %s: value %q, want enable or disable", mn, v))
		}
	}
	if _, err := os.Stat(w.BasePath()); err != nil {
		issues = append(issues, "base file missing: "+w.Root.Base)
	} else if _, err := w.Build(name); err != nil {
		issues = append(issues, err.Error())
	}
	return issues
}
