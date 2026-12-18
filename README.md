# aictx

`aictx` switches opencode between LiteLLM contexts, such as a local gateway and a
remote one. It writes the opencode config for the chosen context and refreshes the
LiteLLM token through [`lite`](https://docs.litellm.ai) when needed.

New here? Start with [docs/GETTING-STARTED.md](docs/GETTING-STARTED.md): it covers installing `lite`
with uniget, setting up a workspace, and example contexts for GitLab, Kubernetes operations,
Grafana and read-only Kubernetes.

## Install

Download the release for your platform (linux or darwin, amd64 or arm64) from
[GitHub releases](https://github.com/Breee/aictx/releases):

```bash
VERSION=v0.2.0
OS=linux        # or darwin
ARCH=amd64      # or arm64
curl -fsSL -o aictx.tar.gz \
  "https://github.com/Breee/aictx/releases/download/${VERSION}/aictx_${OS}_${ARCH}.tar.gz"
tar xzf aictx.tar.gz
install -m 0755 aictx ~/.local/bin/aictx   # or any directory on your PATH
aictx version
```

Or build from source (needs Go 1.26+):

```bash
git clone https://github.com/Breee/aictx && cd aictx
make build          # writes bin/aictx
```

`lite` must be on your PATH for contexts that use `auth: lite`. Install it with
`uniget install lite`.

## Workspace

aictx reads its workspace from `$AICTX_DIR`, then `./aictx` (a repo checkout),
then `~/.config/aictx`. A directory only counts if it holds an `aictx.yaml`, so
a stray folder named `aictx` is never picked up by accident.

```
~/.config/aictx/
  aictx.yaml          # which base to use and which file opencode reads
  base.jsonc          # shared opencode config (agents, MCP, models, ...)
  contexts/
    local.yaml        # one file per context: only what differs from base
    remote.yaml       # a shared gateway; see examples/
```

`aictx.yaml`:

```yaml
base: base.jsonc
target: ~/.config/opencode/opencode.jsonc
```

A context (`contexts/local.yaml`):

```yaml
description: local LiteLLM gateway
provider:
  litellm:
    base_url: http://litellm.localhost/v1
    auth: lite          # token from `lite`, stored per context
```

Or with a static key file instead of `lite`:

```yaml
provider:
  litellm:
    base_url: https://litellm.example.com/v1
    api_key_file: ~/.passage/litellm_key_remote   # must be mode 600
```

An example workspace is in `examples/`. Copy it to `~/.config/aictx` to start.

## Usage

```bash
aictx                     # picker: ↑/↓ choose, enter switch, q quit
aictx switch remote       # switch without the picker
aictx use remote -n       # dry run: print what would change, write nothing
aictx list                # contexts and the active one
aictx status              # active context, and whether the target matches it
aictx show remote         # print the generated opencode config
aictx check remote        # validate a context (key file, mode, base)
aictx login remote        # browser login (lite login --pkce), then refresh the token
aictx version
```

Switching writes the generated config atomically, then the picker closes and prints
`Switched to <name>. Restart opencode to pick it up.`

### First switch

opencode's config path is often a symlink into a dotfiles repo, or a hand-written file.
aictx won't overwrite that silently. The first switch asks once:

```
... is a symlink to ..., not managed by aictx.
aictx will replace it with a generated file. Backup: ~/.config/opencode/opencode.jsonc.aictx.bak
Take it over? [y/N]
```

Answering `y` backs up the old file (never overwriting an earlier backup) and writes the
generated config. Answering anything else changes nothing. After that, switches don't
prompt.

## Login and tokens

- Only `aictx login <name>` opens a browser. Switching never does.
- If a switch needs a login, the picker or `switch` runs the login for you, then retries.
- Each `auth: lite` context gets its own token file, `~/.passage/aictx/<context>.token`
  (mode 600). opencode reads it with `{file:...}`.
- Each context also has its own lite session store, under
  `~/.local/share/aictx/lite/<context>/`. `lite` keeps one session per user, so sharing it
  would let a login for one server evict another's session.
- A switch first checks the stored token against the server. `lite` runs only when that
  check fails, because `lite` takes about 3 seconds per call. The token returned by `lite`
  is checked with the server too, so a stale cached token cannot pass as a successful refresh.
- The picker checks token validity on startup and shows invalid tokens next to their context.
  Selecting the current context refreshes its token even when the generated config is unchanged.

## Model lists

For `auth: lite` and key-file contexts, a switch asks the server for `GET /v1/models` and
adds every model it returns to the generated provider. So a server's full catalog (for
example Bedrock models on a remote gateway) appears in opencode without editing the base.
Aliases in `base.jsonc` are kept. If the server can't be reached, the base list is used.

## Release

Pushing a tag `v*` builds and publishes a release. A manual run of the release workflow
(`workflow_dispatch`) bumps the latest tag (patch, minor or major) and does the same.
Each release builds four binaries (linux and darwin, amd64 and arm64) with the version
set through ldflags. CI runs `make test` on every push.

## Development

```bash
make vet
make test
```

Tests run with a fake `HOME`, so they never touch your `~/.passage` or `~/.config`.
