# Getting started with aictx

aictx keeps one opencode config per *context* and switches between them. A context is a
LiteLLM gateway plus the agents, MCP servers and instructions you want for one job, for
example GitLab work, Kubernetes operations, or Grafana monitoring.

## 1. Install lite and aictx

`aictx` refreshes LiteLLM tokens through `lite`. Install it with uniget:

```bash
uniget install lite
lite --version
```

Install aictx from a GitHub release (linux or darwin, amd64 or arm64), then check it:

```bash
aictx version
```

Or build it: `make build` writes `bin/aictx`.

## 2. Create your workspace

aictx reads `$AICTX_DIR`, or `~/.config/aictx` when that is unset.

```bash
mkdir -p ~/.config/aictx/contexts ~/.config/aictx/prompts
cp examples/aictx.yaml ~/.config/aictx/
cp examples/base.jsonc ~/.config/aictx/
cp examples/contexts/*.yaml ~/.config/aictx/contexts/
cp examples/prompts/*.md ~/.config/aictx/prompts/
```

Edit the copied files:

- `contexts/*.yaml`: replace `litellm.example.com` and `gitlab.example.com` with your hosts.
- `contexts/gitlab.yaml`: GitLab serves MCP itself, so no local server is needed. Sign in once with `opencode mcp auth gitlab-mcp` after the first switch.
- `base.jsonc`: the shared model aliases, permissions and default MCP servers.

Nothing in your live opencode config changes until you switch.

## 3. Log in once per gateway

```bash
aictx login local
aictx login gitlab
```

`aictx login` opens a browser through `lite login --pkce`. Only this command opens a
browser; switching never does. Each context keeps its own token in
`~/.passage/aictx/<context>.token`.

## 4. Switch

```bash
aictx                 # picker: arrow keys, enter to switch, q to quit
aictx switch k8s-read # switch without the picker
aictx status          # which context is active
```

The first switch asks once before it replaces an opencode config that aictx doesn't
manage (for example a symlink into a dotfiles repo). The old file is backed up to
`opencode.jsonc.aictx.bak`. Restart opencode after a switch to pick it up.

## 5. Preview before you switch

```bash
aictx show grafana    # print the generated opencode config
aictx use grafana -n  # dry run: show what would change
aictx check grafana   # validate a context
```

## Example personas

The examples cover four jobs. Each one overrides only what differs from `base.jsonc`.

| Context     | Agent      | MCP server          | Model        | Notes                                   |
|-------------|------------|---------------------|--------------|-----------------------------------------|
| `gitlab`    | `reviewer` | GitLab, built in (`/api/v4/mcp`) | expert | reviews MRs and pipelines, sign in with `opencode mcp auth gitlab-mcp` |
| `k8s-operator` | `operator` | kubernetes       | expert       | asks before every change                |
| `grafana`   | `monitor`  | grafana             | economy      | PromQL first, no dashboard edits        |
| `k8s-read`  | `reader`   | kubernetes `--read-only` | economy | get, describe and logs only           |

Pick one with `aictx switch <name>`, then choose its agent in opencode (Tab switches
between primary agents).

### Adding your own

1. Write `contexts/<name>.yaml` with a `description`, a `provider.litellm` block and an
   `overrides` section for `mcp`, `agent` and `instructions`.
2. Put a system prompt in `prompts/<name>.md` and reference it with `{file:...}` or
   `instructions`.
3. Run `aictx check <name>`, then `aictx login <name>` if it uses `auth: lite`.

Keep secrets out of the files. Use `{file:~/.passage/...}` paths with mode 600.

## Troubleshooting

- **"not logged in"**: run `aictx login <name>`.
- **Switch is slow**: the first switch after a token expires runs `lite` (about 3 seconds).
- **Wrong models**: a switch fetches the server's `/v1/models`. If the server is down, the
  base list is used.
