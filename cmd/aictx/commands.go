package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Breee/aictx/internal/cfg"
)

func needName(args []string) (string, error) {
	if len(args) < 1 || args[0] == "" {
		return "", fmt.Errorf("a context name is required")
	}
	return args[0], nil
}

func cmdList(ws *cfg.Workspace) error {
	active := cfg.ReadActive()
	for _, n := range ws.Names {
		mark := "  "
		if n == active {
			mark = "* "
		}
		fmt.Printf("%s%-12s %s\n", mark, n, ws.Contexts[n].Description)
	}
	return nil
}

func cmdStatus(ws *cfg.Workspace) error {
	active := cfg.ReadActive()
	target := cfg.Expand(ws.Root.Target)
	fmt.Printf("target:  %s\n", target)
	if active == "" {
		fmt.Println("active:  (none applied yet)")
		return nil
	}
	fmt.Printf("active:  %s\n", active)
	gen, err := ws.Build(active)
	if err != nil {
		return err
	}
	cur, err := os.ReadFile(target)
	switch {
	case err != nil:
		fmt.Println("state:   target missing")
	case string(cur) == string(gen):
		fmt.Println("state:   in sync")
	default:
		fmt.Println("state:   drifted (run `aictx diff " + active + "`)")
	}
	return nil
}

func cmdShow(ws *cfg.Workspace, args []string) error {
	name, err := needName(args)
	if err != nil {
		return err
	}
	out, err := ws.Build(name)
	if err != nil {
		return err
	}
	os.Stdout.Write(out)
	return nil
}

func cmdCheck(ws *cfg.Workspace, args []string) error {
	name, err := needName(args)
	if err != nil {
		return err
	}
	issues := ws.Validate(name)
	if len(issues) == 0 {
		fmt.Printf("ok: %s\n", name)
		return nil
	}
	for _, i := range issues {
		fmt.Println("problem:", i)
	}
	return fmt.Errorf("%s has %d problem(s)", name, len(issues))
}

func cmdUse(ws *cfg.Workspace, args []string, diffOnly bool) error {
	fs := flag.NewFlagSet("use", flag.ContinueOnError)
	dry := fs.Bool("n", false, "dry run")
	fs.BoolVar(dry, "dry-run", false, "dry run")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	name, err := needName(fs.Args())
	if err != nil {
		return err
	}
	if issues := ws.Validate(name); len(issues) > 0 {
		for _, i := range issues {
			fmt.Println("problem:", i)
		}
		return fmt.Errorf("refusing to apply %s", name)
	}
	opts := cfg.ApplyOpts{DryRun: *dry || diffOnly}
	if !opts.DryRun && !ws.Managed() {
		if !confirmTakeOver(ws) {
			return fmt.Errorf("not switched: %s is unchanged", cfg.Expand(ws.Root.Target))
		}
		opts.TakeOver = true
	}
	res, err := cfg.Apply(ws, name, opts)
	if cfg.NotLoggedIn(err) {
		// Run the browser login in this terminal, then retry once.
		fmt.Println("Login needed for", name+". Starting login...")
		if lerr := cmdLogin(ws, []string{name}); lerr != nil {
			return lerr
		}
		res, err = cfg.Apply(ws, name, opts)
	}
	if err != nil {
		return err
	}
	if !res.Changed {
		fmt.Printf("%s already matches %s\n", res.Target, name)
	} else {
		fmt.Print(res.Diff)
	}
	if diffOnly || *dry {
		fmt.Println("(dry run: nothing written)")
		return nil
	}
	if res.Backup != "" {
		fmt.Println("backup:", res.Backup)
	}
	if err := cfg.WriteActive(name); err != nil {
		return err
	}
	fmt.Printf("Switched to %s. Restart opencode to pick it up.\n", name)
	return nil
}

// confirmTakeOver asks once before aictx replaces an opencode config it does not manage.
func confirmTakeOver(ws *cfg.Workspace) bool {
	fmt.Println(ws.TakeOverPrompt())
	fmt.Print("Take it over? [y/N] ")
	var answer string
	fmt.Scanln(&answer)
	return strings.EqualFold(strings.TrimSpace(answer), "y") || strings.EqualFold(strings.TrimSpace(answer), "yes")
}

// reorderFlags lets flags appear after the context name (`aictx use local -n`).
func reorderFlags(args []string) []string {
	var flags, pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

// cmdLogin logs into each lite-token server (one `lite --base-url <server> login --pkce`
// per server, so corewire and local keep separate sessions), then refreshes the tokens.
// With a context name it only handles that context; otherwise every lite-token context.
func cmdLogin(ws *cfg.Workspace, args []string) error {
	names := ws.Names
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("unknown flag %q", args[0])
	}
	if len(args) > 0 {
		if _, ok := ws.Contexts[args[0]]; !ok {
			return fmt.Errorf("unknown context %q", args[0])
		}
		names = []string{args[0]}
	}
	seen := map[string]bool{}
	for _, n := range names {
		c := ws.Contexts[n]
		if !c.NeedsLiteToken() {
			continue
		}
		for _, p := range c.Provider {
			if p.Auth != "lite" {
				continue
			}
			root := cfg.LiteRoot(p.BaseURL)
			if seen[n+root] {
				continue
			}
			seen[n+root] = true
			fmt.Println("logging in to", root)
			cmd := cfg.LiteCommand(n, "--base-url", root, "login", "--pkce")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("lite login to %s failed: %w", root, err)
			}
		}
		if err := ws.RefreshLiteTokens(n); err != nil {
			return err
		}
		fmt.Println("token refreshed for", n)
	}
	return nil
}
