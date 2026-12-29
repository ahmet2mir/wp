# wp

`wp` manages **project workspaces**: one git superproject that pins every
repository of a project as a submodule. wp is the engine (submodules,
checks, sync, scaffolding, commits, dependency updates); **it imposes no
structure**: the kinds of repositories, the templates and what a project
holds besides its workspace all come from your configuration.

```
<root>/<project>/            # root: ~/workspaces/projects by default
├── …                        # init.dirs of your config (e.g. config/ private/)
└── workspace/               # the git superproject, agents start here
    ├── .wp.yaml             # marks the workspace: project name + overrides
    ├── …                    # your init.template (e.g. AGENT.md, CLAUDE.md)
    └── <kind path>/<name>   # one directory per kind of your config
```

[`examples/`](examples) is a complete setup to start from: a config with
nine kinds, a template for each, and a workspace skeleton with agent
instructions:

```
~/workspaces/projects/infrapi/
├── config/  private/  tests/  trash/    init.dirs
└── workspace/
    ├── .wp.yaml  AGENT.md  CLAUDE.md  .claude/settings.json  .commits/
    ├── code/  ci/  docs/
    └── deploy/{envs,terraform,packages,images,charts,puppet}/
```

## Install

With [bin](https://github.com/marcosnils/bin), which picks the right release
asset and keeps it up to date (`bin update`):

```sh
bin install github.com/ahmet2mir/wp
```

With the install script (latest release, checksum verified), on Linux and
macOS:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/ahmet2mir/wp/main/install.sh)"
```

on Windows (PowerShell):

```powershell
powershell -ExecutionPolicy Bypass -c "irm https://raw.githubusercontent.com/ahmet2mir/wp/main/install.ps1 | iex"
```

Both scripts read `VERSION` (e.g. `1.0.0`, default: latest) and
`INSTALL_DIR`. Defaults: `/usr/local/bin` (sudo if needed) on Linux and
macOS; `%LOCALAPPDATA%\Programs\wp` on Windows, added to the user `PATH`.
Examples:

```sh
INSTALL_DIR=~/.local/bin bash -c "$(curl -fsSL https://raw.githubusercontent.com/ahmet2mir/wp/main/install.sh)"
```

```powershell
$env:VERSION = '1.0.0'; irm https://raw.githubusercontent.com/ahmet2mir/wp/main/install.ps1 | iex
```

With Go:

```sh
go install github.com/ahmet2mir/wp@latest
```

Manually from the [releases](https://github.com/ahmet2mir/wp/releases):

```sh
VERSION=1.0.0
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSL "https://github.com/ahmet2mir/wp/releases/download/v${VERSION}/wp_${VERSION}_${OS}_${ARCH}.tar.gz" \
  | tar -xz wp
sudo install wp /usr/local/bin/
wp --version
```

On Windows, download the `windows_amd64.zip` or `windows_arm64.zip` archive.
On macOS, the binaries are not signed: one downloaded with a browser needs
`xattr -d com.apple.quarantine ./wp` once (bin, the script, curl and Go
are not affected).

From a clone: `make install` (`~/.local/bin/wp`).

Then the shell integration (completion, and a real `cd` for `wp o`):

```sh
# ~/.bashrc or ~/.zshrc
source <(wp completion bash)          # or: wp completion zsh
eval "$(wp shell)"
```

```powershell
# $PROFILE
wp completion powershell | Out-String | Invoke-Expression
Invoke-Expression (& wp shell powershell | Out-String)
```

### Setup

```sh
wp config init        # commented ~/.config/wp/config.yaml, nothing active
```

Then define your structure in `~/.config/wp/config.yaml`, or adopt the
examples:

```sh
cp examples/config.yaml ~/.config/wp/config.yaml
mkdir -p ~/.config/wp/templates && cp -r examples/templates/* ~/.config/wp/templates/
```

## Usage

```sh
wp o infrapi                             # cd into the project workspace (see Shell integration)
wp oa infrapi                            # run the agent (claude) in it, the former :pc
wp oa infrapi -- --continue              # arguments for the agent
wp oa infrapi -a codex   wp oa infrapi -x codex
wp projects

wp init infrapi                          # ~/workspaces/projects/infrapi ($WP_ROOT)
wp get git@github.com:infrapi/workspace.git   # or clone an existing workspace
cd ~/workspaces/projects/infrapi/workspace

wp add code gateway --url git@gitlab.example.com:infrapi/gateway.git   # existing repository
wp add chart gateway                     # new repository from the template of the chart kind
wp add code tool -t go --set goVersion=1.25 -y
wp add package gateway --empty           # new, empty repository
wp mv deploy/chart/gw chart              # move a repository into a kind directory
wp rename code/old new                   # rename a repository (--url for a new remote)
wp del old-service                       # remove a repository (checks nothing is lost)

wp check                                 # declared? present? clean? in sync?
wp check -f -q                           # fetch first, only show problems
wp sync                                  # clone missing submodules, fast-forward clean ones
wp deps                                  # update Go dependencies of every repository
wp deps --check -k code                  # only list available updates
wp commit                                # commit the messages of .commits/ (alias: wp c)
wp foreach -- git log -1 --oneline
wp list            wp list --kinds       wp templates [name]
cd "$(wp path gateway)"
```

`wp add` and `wp adopt` never commit in the workspace: they stage
`.gitmodules` and the gitlinks. Commits happen with `wp commit`.

### Prepared commit messages

Agents write one message per repository in `.commits/` (`commits_dir`),
named after the repository path (`/` becomes `-`):

| Repository | Message |
|---|---|
| `code/gateway` | `.commits/code-gateway.txt` |
| `deploy/charts/gateway` | `.commits/deploy-charts-gateway.txt` |
| the workspace | `.commits/workspace.txt` |

`wp deps` writes them too (`chore(deps): update Go dependencies`, one
bullet per direct change, the go directive, a count of indirect changes),
or appends its bullets to the message already pending for the repository.
`wp check` reports pending messages (`message`), `wp commit` commits them.

`remote` (user config or `.wp.yaml`) is the pattern of the repositories
`wp add` creates and must contain `{name}`; `wp check` and `wp config`
warn otherwise, and `wp add` refuses to use it.

### Shell integration

A program cannot change the directory of its parent shell: without help
`wp o <project>` starts a sub-shell in the workspace (`$SHELL`; `pwsh`,
`powershell` or `cmd` on Windows). The `wp` function printed by `wp shell`
(bash/zsh) or `wp shell powershell` makes it a real `cd`, see Install.

`wp o` replaces `:p`, `wp oa` replaces `:pc`, and
`wp init <project> && wp oa <project>` replaces `:pcn`.

## Commands

| Command | What it does |
|---|---|
| `wp init [project\|path]` | Create `<project>/workspace/` (`git init`), the `init.dirs` next to it, render `init.template` into it (else only `.wp.yaml`) and a directory per kind. On an existing project only missing files are written. |
| `wp add <kind> <name>` | `--url`: `git submodule add` an existing repository. Otherwise scaffold the kind template (or `-t`, or `--empty`), `git init`, initial commit, set origin from the remote pattern and register the submodule. |
| `wp mv <repo> <kind>[/<name>]` | Move a submodule into the directory of a kind (`git mv`, `.gitmodules` updated, staged): fixes `layout` warnings. |
| `wp del <repo>` / `wp rm` | Remove a submodule: `deinit`, `git rm` (staged), its `.git/modules` directory, emptied directories and pending message. Refused when uncommitted, untracked, unpushed work or a stash would be lost (`--force`); asks for confirmation (`-y`); `--keep` only unregisters it; never touches the remote. |
| `wp rename <repo> <new-name>` | Rename a submodule in its directory: `git mv`, submodule name, `.git/modules` and pending message follow; `--url` sets a new remote URL (`.gitmodules` and origin). |
| `wp get <url> [project]` | Clone an existing workspace into `<root>/<project>/workspace` with its submodules (on their tracked branch) and the `init.dirs`; the project name comes from the URL (`…/infrapi/workspace.git` → `infrapi`) or `.wp.yaml`; a repository without `.wp.yaml` gets one, to commit. |
| `wp adopt [path...]` | Register nested plain clones as submodules (`--absorb` moves their `.git` into the workspace). |
| `wp check` | Like `check-repo`: orphan repositories, missing submodules, URL mismatches, dirty trees, ahead/behind/diverged, no upstream, layout. `--json`, `--strict`. Exit 1 on errors. |
| `wp sync` | Fast-forward the workspace, clone missing submodules on their branch, fetch and fast-forward clean repositories. Never resets anything. |
| `wp open <project>` / `wp o` | Go to the project workspace: a real `cd` with the `wp shell` function, a sub-shell otherwise. `--path` prints the directory. |
| `wp open-agent <project>` / `wp oa` | `cd` into the workspace and `exec` the agent (`claude` by default, see configuration), after a one-line `wp check` summary. |
| `wp shell [bash\|zsh\|powershell]` | Print the `wp` function that makes `wp o` change the current directory (default: powershell on Windows, bash elsewhere). |
| `wp projects` | List the projects of the root directory. |
| `wp deps [repo...]` | Update dependencies per technology: Go (`go get -u -t ./...`, `go mod tidy`, `go mod vendor` when vendored) for every `go.mod`. `--check` lists updates, `--patch`, `--test`. Writes the commit message to `.commits/<repo>.txt` (or appends to the pending one; `--no-message`). Skips modules whose `go.mod`/`go.sum` are dirty. |
| `wp commit [repo...]` / `wp c` | For each message in `.commits/`: `git add -A`, `git commit -F`, then remove the message (kept on failure). In a repository: that one only (like `git cmi`); at the root: all, the workspace last. `-n` lists, `-e` edits. |
| `wp foreach -- cmd` | Run a command in every repository (`-k kind`). |
| `wp config` | Print the effective configuration; `wp config init` / `edit` manage the user file. |
| `wp templates [name\|source]` | List the templates (and the remote ones of the configuration, cached or not), or show the questions of one; `--update` downloads the remote templates again. |
| `wp list`, `wp path`, `wp agent` | Inspect; `wp agent` refreshes the wp:repos block of the `agent_file`. |

## Migrating an existing project

```sh
cd ~/workspaces/projects/infrapi/workspace
wp init            # adds .wp.yaml (and your init.template files) without touching existing ones
wp check           # plain clones show up as "orphan"
wp adopt --absorb  # they become submodules
git commit -m "chore: track repositories as submodules"
```

Each kind is a directory of repositories: once kinds are defined, `wp check`
reports a repository outside them (`layout`) with the fix:

```
warn deploy/chart/infrapi: outside the kinds: move it: wp mv deploy/chart/infrapi chart (-> deploy/charts/infrapi)
warn ci: outside the kinds: ci is the directory of the ci kind, its repositories go inside: wp mv ci ci/<name>
warn stuff/odd: outside the kinds: add a kind with path "stuff" (wp config edit, or kinds: in .wp.yaml), or wp mv stuff/odd <kind>
```

```sh
wp mv deploy/chart/infrapi chart     # -> deploy/charts/infrapi
wp mv ci ci/pipelines                # a repository at a kind path moves inside it
```

## Configuration

Settings are layered, lowest to highest priority:

1. tool defaults, no structure: branch `main`, agent `claude`,
   `commits_dir: .commits`;
2. **`~/.config/wp/config.yaml`** (`$WP_CONFIG`), shared by every project;
3. the **`.wp.yaml`** of a workspace, which overrides it for that project.

`wp config` prints the effective result for the current directory,
`wp config init` writes a commented user config, `wp config edit` opens it.

```yaml
# ~/.config/wp/config.yaml
root: ~/workspaces/projects                             # $WP_ROOT wins
init:                                                   # what wp init creates
  dirs: [config, private, tests, trash]                 #   next to workspace/
  template: workspace                                   #   rendered into workspace/
agent: claude-code -s                                   # run by `wp oa <project>`
agents:                                                 # `wp oa <project> -a <name>`
  codex: codex
remote: "git@gitlab.example.com:{project}/{name}.git"   # origin of new repositories
branch: main
template_dirs: [~/src/wp-templates]                     # relative to this file or absolute
agent_file: AGENT.md                                    # file holding the wp:repos block
commits_dir: .commits                                   # prepared commit messages
kinds:                                                  # wp add <kind> <name>
  code:   {path: code}
  deploy: {path: deploy/envs, template: deploy}
  chart:  {path: deploy/charts, template: chart}
```

```yaml
# <project>/workspace/.wp.yaml: the project name, plus any override
project: infrapi
branch: develop                                         # scalars replace the user value
agent: claude --model opus
ignore: [extras/upstream-clone]                         # not reported as orphans
kinds:                                                  # added, or replaced by name
  chart:
    path: deploy/charts
    template: infrapi-chart                             # e.g. from .wp/templates/
  terraform:
    path: deploy/terraform
    remote: "git@gitlab.example.com:infra/tf-{name}.git"   # per-kind remote
```

Without kinds, `wp add` has nothing to create and `wp check` skips the
layout; without `init`, `wp init` only creates `workspace/.wp.yaml`.
Complete, commented examples: [`examples/config.yaml`](examples/config.yaml)
and [`examples/workspace/.wp.yaml`](examples/workspace/.wp.yaml).

`template_dirs` and `ignore` are concatenated (workspace first). Remote
patterns take `{project}`, `{kind}` and `{name}` (required) and cannot
contain spaces. For `wp oa`, `$WP_AGENT`, `-a <name>` and `-x <command>`
override the configured agent.

## Templates

Searched in order, first match wins:

1. `template_dirs` (of `.wp.yaml`, then of the user config)
2. `<workspace>/.wp/templates/<name>/`
3. `~/.config/wp/templates/<name>/` (`$WP_TEMPLATES`)

or a **remote source**, fetched with
[HashiCorp go-getter](https://github.com/hashicorp/go-getter) using the
Terraform module syntax, anywhere a template is expected (`template` of a
kind, `init.template`, `-t`):

```yaml
kinds:
  chart:
    path: deploy/charts
    template: git@gitlab.example.com:templates/helm.git               # the whole repository
  terraform:
    path: deploy/terraform
    template: git@gitlab.example.com:templates/all.git//terraform?ref=v1.2.0
  go:
    path: code
    template: github.com/org/wp-templates//go
```

`//dir` picks a sub-directory, `?ref=` a tag, branch or commit; `git::`,
`https://` archives and the github/gitlab shorthands work as in Terraform.
Sources are downloaded once to `~/.cache/wp/templates` (`$WP_CACHE`) and
refreshed only by `wp templates --update`; `wp templates` shows which are
cached. A template repository's `.git` is never copied. Local directories
are written `./dir`, `../dir`, `/dir` or `~/dir`.

wp ships no template. [`examples/templates`](examples/templates) has one per
example kind plus `workspace`, the skeleton of `wp init`;
[`terraform`](examples/templates/terraform) uses every feature below.

A template is a directory rendered with Go `text/template`:

```
chart/
├── template.yaml
├── Chart.yaml.tmpl                         rendered, written as Chart.yaml
├── .helmignore                             copied verbatim
└── templates/
    ├── deployment.yaml.tmpl
    └── [[ if .ingress ]]ingress.yaml[[ end ]].tmpl   conditional file
```

- Only `*.tmpl` files are rendered, the suffix is dropped; other files are
  copied as is.
- Paths are always rendered; a path with an empty segment is skipped.
- Files under `bin/` or ending in `.sh` are executable.

```yaml
# template.yaml
description: Helm chart
delims: ["[[", "]]"]          # when rendered files also contain {{ }} (Helm)
questions:
  - name: port                # available as [[ .port ]]
    prompt: Container port
    type: int                 # string (default), int, bool, choice, list
    default: "8080"           # itself a template
  - name: ingress
    type: bool
  - name: host
    default: "[[ .Name ]].example.com"
    when: "[[ .ingress ]]"    # asked only when it renders "true"
  - name: size
    type: choice
    choices: [small, large]
```

A `repeat` rule renders a sub-directory once per item of a `list`
question (the `deploy` template creates `envs/<env>/` this way):

```yaml
questions:
  - name: environments
    type: list                # "dev,staging,prod" -> [dev staging prod]
    default: "dev,staging,prod"
repeat:
  - dir: "envs/{{ .env }}"    # source directory, named with the variable
    over: environments
    as: env                   # current item, available as {{ .env }}
```

Always available: `.Name`, `.Project`, `.Kind`, `.Path`, `.Remote`,
`.Branch`. Functions: `lower upper title snake kebab camel trim trimPrefix
trimSuffix replace split join contains hasPrefix hasSuffix quote default
year now`.

Questions are asked on a terminal; `--set key=value` answers one, `-y`
takes every default (also when stdin is not a terminal).


## Development

```sh
make test lint build
make snapshot          # goreleaser: every platform in dist/, nothing published
```

Releases are automatic, from the conventional commits: on every push to
`main`, [semantic-release](https://semantic-release.gitbook.io) computes the
next version (`fix:` patch, `feat:` minor, `!` or `BREAKING CHANGE:`
major), creates the `vX.Y.Z` tag and the GitHub release with its notes,
then GoReleaser uploads the archives (linux, darwin, windows × amd64,
arm64) and `checksums.txt` to it. CI tests on Linux, macOS and Windows.

## License

[MIT](LICENSE)
