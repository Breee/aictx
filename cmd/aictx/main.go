// Command aictx switches opencode between named contexts (local, remote, ...).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Breee/aictx/internal/cfg"
	"github.com/Breee/aictx/internal/tui"
)

var (
	version   = "dev"
	gitCommit = "none"
	buildDate = "unknown"
)

const usage = `aictx: switch opencode contexts

Usage:
  aictx                       open the interactive picker (TUI), same as switch
  aictx list                  list contexts
  aictx status                show the active context and whether the target matches it
  aictx show <name>           print the generated opencode config
  aictx diff <name>           show what switching would change
  aictx check <name>          validate a context (key file, mode, base)
  aictx switch [name] [flags] pick a context (TUI), or apply <name>; refreshes the lite token
  aictx use <name> [flags]    same as switch <name>
  aictx login [name]          lite login --pkce per lite-token server, then refresh tokens
  aictx version               print the version

Flags for use:
  -n, --dry-run               print the diff, write nothing

Environment:
  AICTX_DIR   aictx workspace directory

Workspace lookup order: $AICTX_DIR, then ./aictx (a repo checkout), then
~/.config/aictx. A directory only counts if it holds an aictx.yaml.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "aictx:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		ws, err := workspace()
		if err != nil {
			return err
		}
		return tui.Run(ws)
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	case "version", "--version":
		fmt.Printf("aictx %s (%s, %s)\n", version, gitCommit, buildDate)
		return nil
	}

	ws, err := workspace()
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		return cmdList(ws)
	case "status":
		return cmdStatus(ws)
	case "show":
		return cmdShow(ws, args[1:])
	case "diff":
		return cmdUse(ws, args[1:], true)
	case "check":
		return cmdCheck(ws, args[1:])
	case "use", "switch":
		if args[0] == "switch" && len(args) == 1 {
			return tui.Run(ws)
		}
		return cmdUse(ws, args[1:], false)
	case "login":
		return cmdLogin(ws, args[1:])
	}
	return fmt.Errorf("unknown command %q (see aictx help)", args[0])
}

// workspace finds the aictx directory: $AICTX_DIR, then ./aictx (a repo
// checkout), then ~/.config/aictx. A directory only counts if it holds an
// aictx.yaml, so a stray folder named aictx is never picked up by accident.
func workspace() (*cfg.Workspace, error) {
	candidates := []string{os.Getenv("AICTX_DIR"), "aictx"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "aictx"))
	}
	for _, d := range candidates {
		if d == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "aictx.yaml")); err == nil {
			return cfg.Load(d)
		}
	}
	return nil, fmt.Errorf("no aictx.yaml found in $AICTX_DIR, ./aictx, or ~/.config/aictx: create it or set AICTX_DIR")
}
