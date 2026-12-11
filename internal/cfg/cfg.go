// Package cfg loads aictx contexts and builds the merged opencode config.
package cfg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Root is aictx.yaml: where the shared base lives and where output is written.
type Root struct {
	Base   string `yaml:"base"`
	Target string `yaml:"target"`
}

// Provider points one opencode provider at a LiteLLM (or other) endpoint.
type Provider struct {
	BaseURL    string `yaml:"base_url"`
	APIKeyFile string `yaml:"api_key_file"`
	Auth       string `yaml:"auth"` // "lite": use the token minted by `lite`, see token.go
}

// Context is one file in contexts/. It holds only what differs from base.
type Context struct {
	Description string              `yaml:"description"`
	Provider    map[string]Provider `yaml:"provider"`
	MCP         map[string]string   `yaml:"mcp"` // "enable" | "disable"
	Overrides   map[string]any      `yaml:"overrides"`
}

// BaseURL returns the server URL of the context's LiteLLM provider, for display.
func (c Context) BaseURL() string {
	for _, p := range c.Provider {
		if p.BaseURL != "" {
			return p.BaseURL
		}
	}
	return ""
}

// Workspace is a loaded aictx directory.
type Workspace struct {
	Dir      string
	Root     Root
	Contexts map[string]Context
	Names    []string
	// Offline skips fetching model lists from servers (tests).
	Offline bool
}

// Load reads aictx.yaml and contexts/*.yaml from dir.
func Load(dir string) (*Workspace, error) {
	rootRaw, err := os.ReadFile(filepath.Join(dir, "aictx.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read aictx.yaml: %w", err)
	}
	var root Root
	if err := yaml.Unmarshal(rootRaw, &root); err != nil {
		return nil, fmt.Errorf("parse aictx.yaml: %w", err)
	}
	if root.Base == "" {
		root.Base = "base.jsonc"
	}
	if root.Target == "" {
		root.Target = "~/.config/opencode/opencode.jsonc"
	}

	files, err := filepath.Glob(filepath.Join(dir, "contexts", "*.yaml"))
	if err != nil {
		return nil, err
	}
	w := &Workspace{Dir: dir, Root: root, Contexts: map[string]Context{}}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".yaml")
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var c Context
		if err := yaml.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("parse %s: %w", f, err)
		}
		w.Contexts[name] = c
		w.Names = append(w.Names, name)
	}
	sort.Strings(w.Names)
	return w, nil
}

// Build returns the generated opencode config for a context.
// Order: base, then the context's provider/mcp settings, then overrides.
func (w *Workspace) Build(name string) ([]byte, error) {
	c, ok := w.Contexts[name]
	if !ok {
		return nil, fmt.Errorf("unknown context %q (known: %s)", name, strings.Join(w.Names, ", "))
	}
	raw, err := os.ReadFile(w.BasePath())
	if err != nil {
		return nil, fmt.Errorf("read base: %w", err)
	}
	base, err := ParseJSONC(raw)
	if err != nil {
		return nil, fmt.Errorf("parse base %s: %w", w.Root.Base, err)
	}

	for pn, p := range c.Provider {
		prov := getMap(base, "provider", pn)
		if _, ok := prov["npm"]; !ok {
			prov["npm"] = "@ai-sdk/openai-compatible"
		}
		if _, ok := prov["name"]; !ok {
			prov["name"] = pn + " (" + name + ")"
		}
		opts := getMap(base, "provider", pn, "options")
		if p.BaseURL != "" {
			opts["baseURL"] = p.BaseURL
		}
		keyFile := ""
		switch {
		case p.Auth == "lite":
			keyFile = TokenPath(name)
			opts["apiKey"] = "{file:" + keyFile + "}"
		case p.APIKeyFile != "":
			keyFile = Expand(p.APIKeyFile)
			opts["apiKey"] = "{file:" + p.APIKeyFile + "}"
		}
		// The server is the source of truth: list exactly what it serves.
		// Unreachable server: keep the base list (if any).
		if p.BaseURL != "" && keyFile != "" && !w.Offline {
			if ids, err := FetchModels(p.BaseURL, keyFile); err == nil {
				models := map[string]any{}
				for _, id := range ids {
					models[id] = map[string]any{"name": id}
				}
				getMap(base, "provider", pn)["models"] = models
			}
		}
	}
	// A gateway context shows only its gateway providers; without providers
	// opencode keeps its default providers (opencode, Copilot, ...).
	if len(c.Provider) > 0 {
		names := make([]any, 0, len(c.Provider))
		for pn := range c.Provider {
			names = append(names, pn)
		}
		sort.Slice(names, func(i, j int) bool { return names[i].(string) < names[j].(string) })
		base["enabled_providers"] = names
	}
	for mn, v := range c.MCP {
		getMap(base, "mcp", mn)["enabled"] = v == "enable"
	}
	deepMerge(base, c.Overrides)

	body, err := json.MarshalIndent(base, "", "  ")
	if err != nil {
		return nil, err
	}
	return []byte(Header(name) + string(body) + "\n"), nil
}

// BasePath resolves the base config: absolute or ~ paths as-is, relative paths against the workspace.
func (w *Workspace) BasePath() string {
	p := Expand(w.Root.Base)
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(w.Dir, p)
}

// Header marks generated files so they are never mistaken for hand-written ones.
func Header(name string) string {
	return fmt.Sprintf("// Generated by aictx from contexts/%s.yaml. Do not edit: change the context and run `aictx use %s`.\n", name, name)
}

// IsGenerated reports whether content was written by aictx.
func IsGenerated(content []byte) bool {
	return strings.HasPrefix(string(content), "// Generated by aictx")
}

// Expand resolves a leading ~/ to the home directory.
func Expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// deepMerge merges src into dst. Objects merge recursively, other values replace,
// and null deletes the key.
func deepMerge(dst, src map[string]any) {
	for k, v := range src {
		if v == nil {
			delete(dst, k)
			continue
		}
		sm, sok := v.(map[string]any)
		if !sok {
			dst[k] = v
			continue
		}
		dm, dok := dst[k].(map[string]any)
		if !dok {
			dm = map[string]any{}
			dst[k] = dm
		}
		deepMerge(dm, sm)
	}
}

// getMap returns the nested object at keys, creating missing levels.
func getMap(m map[string]any, keys ...string) map[string]any {
	cur := m
	for _, k := range keys {
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	return cur
}
