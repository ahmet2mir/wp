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

Commands are grouped by what they act on: `wp project …` (alias `p`),
`wp repo …` (`r`), `wp template …` (`t`), `wp config …`. Global options:

- **`-p, --project <name>`**: act on a project from anywhere; without it,
  the workspace containing the current directory;
- **`--root <dir>`**: the directory holding the projects, over `$WP_ROOT`,
  the `root` of the config and `~/workspaces/projects`;
- `-C <dir>`, `--no-color`.

A project is known to wp (`wp project list`, `-p`, `wp o`, completion)
only when its `workspace/.wp.yaml` declares its name, `project: <name>`:
`wp project new` and `wp project get` write it, `wp st` warns when it is
missing, and `wp project list` reports the directories without one. Both
also warn about a conflicting name (a `.wp.yaml` copied from another
project, say): a name declared by several workspaces, or the directory name
of another project. A name that only differs from its own directory is fine.

```sh
# daily shortcuts
wp o infrapi                     # cd into the project workspace (see Shell integration)
wp oa infrapi                    # run the agent (claude) in it, the former :pc
wp oa infrapi -- --continue      # arguments for the agent (-a codex, -x <cmd>)
wp st                            # status of every repository, local
wp sync                          # clone missing submodules, fast-forward clean ones
wp c                             # commit the prepared messages of .commits/

# projects
wp project new infrapi           # ~/workspaces/projects/infrapi ($WP_ROOT)
wp project get git@github.com:infrapi/workspace.git   # clone an existing workspace
wp project list
wp project check -p infrapi      # fetch, validate, exit 1 on errors (CI)
wp project del old-project       # workspace only; --all also removes config/, private/…

# repositories (here: of the current workspace)
wp repo add code gateway --url git@gitlab.example.com:infrapi/gateway.git   # existing
wp repo add chart gateway        # new, from the template of the chart kind
wp repo add -p infrapi code tool -t go --set goVersion=1.25 -y
wp repo mv deploy/chart/gw chart # move into a kind directory
wp repo rename code/old new      # rename (--url for a new remote)
wp repo del old-service          # remove (checks nothing is lost)
wp repo deps --check -k code     # dependency updates (Go)
wp repo exec -- git log -1 --oneline
wp repo list --kinds
cd "$(wp repo path gateway)"

# templates and configuration
wp template list    wp template show chart    wp template update
wp config           wp config edit
```

`wp repo add` and `wp repo adopt` never commit in the workspace: they stage
`.gitmodules` and the gitlinks. Commits happen with `wp c`.

### Prepared commit messages

Agents write one message per repository in `.commits/` (`commits_dir`),
named after the repository path (`/` becomes `-`):

| Repository | Message |
|---|---|
| `code/gateway` | `.commits/code-gateway.txt` |
| `deploy/charts/gateway` | `.commits/deploy-charts-gateway.txt` |
| the workspace | `.commits/workspace.txt` |

`wp repo deps` writes them too (`chore(deps): update Go dependencies`, one
bullet per direct change, the go directive, a count of indirect changes),
or appends its bullets to the message already pending for the repository.
`wp st` reports pending messages (`message`), `wp c` commits them.

`remote` (user config or `.wp.yaml`) is the pattern of the repositories
`wp repo add` creates and must contain `{name}`; `wp st` and `wp config`
warn otherwise, and `wp repo add` refuses to use it.

### Shell integration

A program cannot change the directory of its parent shell: without help
`wp o <project>` starts a sub-shell in the workspace (`$SHELL`; `pwsh`,
`powershell` or `cmd` on Windows). The `wp` function printed by `wp shell`
(bash/zsh) or `wp shell powershell` makes it a real `cd`, see Install.

`wp o` replaces `:p`, `wp oa` replaces `:pc`, and
`wp project new <project> && wp oa <project>` replaces `:pcn`.

## Commands

| Command | What it does |
|---|---|
| **`wp project`** (`p`) | |
| `new [project\|path]` | Create `<project>/workspace/` (`git init`), the `init.dirs` next to it, render `init.template` into it (else only `.wp.yaml`) and a directory per kind. On an existing project only missing files are written. |
| `get <url> [project]` | Clone an existing workspace into `<root>/<project>/workspace` with its submodules (on their tracked branch) and the `init.dirs`; the name comes from the URL (`…/infrapi/workspace.git` → `infrapi`) or `.wp.yaml`; a repository without `.wp.yaml` gets one, to commit. |
| `list` (`ls`) | List the projects of the root directory: repositories, origin of the workspace, path. |
| `open [project]` (`o`) | Go to the project workspace: a real `cd` with the `wp shell` function, a sub-shell otherwise; `--path` prints the directory. |
| `agent [project...] [-- args]` (`oa`) | Run the default agent (or `-a <name>`) after a one-line status summary: a command `exec`'d in the workspace, or a container holding only the workspaces (several with `-p a -p b`). See [Agents](#agents). |
| `status` (`st`) | Branch, sync state, changes and findings of every repository; local, no network, always exits 0. |
| `check` | Fetch, then validate like `check-repo`: orphan, missing, URL mismatch, dirty, ahead/behind/diverged, no upstream, layout. Exit 1 on errors, 2 on warnings with `--strict`; `--json`, `--no-fetch`. |
| `sync` | Fast-forward the workspace, clone missing submodules on their branch, fetch and fast-forward clean repositories. Never resets anything. |
| `commit [repo...]` (`c`) | For each message in `.commits/`: `git add -A`, `git commit -F`, then remove the message (kept on failure). In a repository: that one only (like `git cmi`); at the root: all, the workspace last. `-n` lists, `-e` edits. |
| `del [project]` (`rm`) | Delete the workspace (`--all`: also the `init.dirs`). Refused when uncommitted, untracked, unpushed work, a stash or pending messages would be lost in any repository (`--force`); confirm by typing the project name (`-y`). |
| `refresh` | Rewrite the wp:repos block of the `agent_file`. |
| **`wp repo`** (`r`) | |
| `add <kind> <name>` | `--url`: `git submodule add` an existing repository. Otherwise scaffold the kind template (or `-t`, or `--empty`), `git init`, initial commit, set origin from the remote pattern and register the submodule. |
| `adopt [path...]` | Register nested plain clones as submodules (`--absorb` moves their `.git` into the workspace). |
| `del <repo>` (`rm`) | Remove a submodule: `deinit`, `git rm` (staged), its `.git/modules` directory, emptied directories and pending message. Refused when work would be lost (`--force`); asks for confirmation (`-y`); `--keep` only unregisters it. |
| `mv <repo> <kind>[/<name>]` | Move a submodule into the directory of a kind (`git mv`, submodule name and pending message follow): fixes `layout` warnings. |
| `rename <repo> <new-name>` | Rename a submodule in its directory; `--url` sets a new remote URL (`.gitmodules` and origin). |
| `list [--kinds]` (`ls`) | List the repositories, or the kinds. |
| `path <repo>` | Print the absolute path of a repository (or of the workspace). |
| `deps [repo...]` | Update dependencies per technology: Go (`go get -u -t ./...`, `go mod tidy`, `go mod vendor` when vendored) for every `go.mod`. `--check` lists updates, `--patch`, `--test`. Writes the commit message to `.commits/<repo>.txt` (or appends to the pending one). |
| `exec -- <cmd>` | Run a command in every repository (`-k kind`). |
| **`wp template`** (`t`) | `list`, `show <name\|source>` (questions), `update [source]` (download the remote templates again). |
| **`wp config`** | `show` (default), `init`, `edit`. |
| **`wp shell [bash\|zsh\|powershell]`** | Print the `wp` function that makes `wp o` / `wp project open` change the current directory. |
| **Shortcuts** | `wp o`, `wp oa`, `wp st`, `wp sync`, `wp c` = `wp project open`, `agent`, `status`, `sync`, `commit`. |

Remote repositories are never touched by any command.

## Agents

`wp oa <project>` runs the default agent of `~/.config/wp/config.yaml`.
An agent is either a **command**, run on the host in the workspace (a
script is a command too), or a **container** (podman or docker) that
holds **only the workspaces**: no `config/`, no `private/`, no home,
unless the agent mounts something. Each project is mounted at
`/workspace/<project>`, one or several (`wp oa -p infrapi -p puppet`), the
agent starting in the first one, so that it changes several projects with
their local context and keeps the same paths either way.

```yaml
agent: claude-box                          # the default agent
agents:
  claude: claude                           # a command
  claude-sh: [~/bin/claude-code.sh, -s, --]
  claude-box:
    container:
      image: localhost/claude-code-devcontainer:latest   # built outside wp
      mounts: [.gitconfig, "~/.claude-containers:.claude:rw"]   # nothing by default
      env: {CLAUDE_CONFIG_DIR: "{home}/.claude"}
      command: ["{home}/.local/bin/claude"]
      extra_project_args: [--add-dir, "{path}"]           # the other projects
```

```sh
wp oa infrapi -- --continue                # the default agent
wp oa -p infrapi -p puppet --oauth         # both workspaces, MCP OAuth callback port
wp oa infrapi -a claude                    # another agent
wp oa infrapi -x bash                      # a shell in the agent's container, to try it
wp oa infrapi --mount .ssh/known_hosts -e DEBUG=1 --print   # show the command line
```

A container takes `engine`, `image`, `hostname`, `workdir` (the workspaces are
mounted at `<workdir>/<project>`, `/workspace/<project>` by default), `home`, `user`, `selinux`, `mounts` (`src[:dst][:ro|rw]`), `mounts_file`,
`env`, `pass_env`, `oauth_port`, `command`, `wrapper`,
`extra_project_args` and `args`; see
[`examples/config.yaml`](examples/config.yaml). `--engine`, `--image`,
`--workdir`, `--mount`, `-e` and `--oauth` override them for one run. wp
runs as the host user (podman `--userns=keep-id`, docker `--user`) and
relabels the mounts on SELinux.

Agents are defined in the user config only. A workspace `.wp.yaml`, which
the agent can write, may choose an agent **by name**, never a command nor
a definition: otherwise an agent could escape its container at the next
`wp oa`. wp ignores the rest and `wp st` warns.

## Migrating an existing project

```sh
cd ~/workspaces/projects/infrapi/workspace
wp project new           # adds .wp.yaml (and your init.template files) without touching existing ones
wp st                    # plain clones show up as "orphan"
wp repo adopt --absorb   # they become submodules
git commit -m "chore: track repositories as submodules"
```

Each kind is a directory of repositories: once kinds are defined, `wp st`
reports a repository outside them (`layout`) with the fix:

```
warn deploy/chart/infrapi: outside the kinds: move it: wp repo mv deploy/chart/infrapi chart (-> deploy/charts/infrapi)
warn ci: outside the kinds: ci is the directory of the ci kind, its repositories go inside: wp repo mv ci ci/<name>
warn stuff/odd: outside the kinds: add a kind with path "stuff" (wp config edit, or kinds: in .wp.yaml), or wp repo mv stuff/odd <kind>
```

```sh
wp repo mv deploy/chart/infrapi chart     # -> deploy/charts/infrapi
wp repo mv ci ci/pipelines                # a repository at a kind path moves inside it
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
init:                                                   # what wp project new creates
  dirs: [config, private, tests, trash]                 #   next to workspace/
  template: workspace                                   #   rendered into workspace/
agent: claude-box                                       # default agent of `wp oa`
agents:                                                 # commands or containers, see Agents
  codex: codex
  claude-box:
    container: {image: localhost/claude-code:latest}
remote: "git@gitlab.example.com:{project}/{name}.git"   # origin of new repositories
branch: main
template_dirs: [~/src/wp-templates]                     # relative to this file or absolute
agent_file: AGENT.md                                    # file holding the wp:repos block
commits_dir: .commits                                   # prepared commit messages
kinds:                                                  # wp repo add <kind> <name>
  code:   {path: code}
  deploy: {path: deploy/envs, template: deploy}
  chart:  {path: deploy/charts, template: chart}
```

```yaml
# <project>/workspace/.wp.yaml: the project name, plus any override
project: infrapi
branch: develop                                         # scalars replace the user value
agent: codex                                            # by name only
ignore: [extras/upstream-clone]                         # not reported as orphans
kinds:                                                  # added, or replaced by name
  chart:
    path: deploy/charts
    template: infrapi-chart                             # e.g. from .wp/templates/
  terraform:
    path: deploy/terraform
    remote: "git@gitlab.example.com:infra/tf-{name}.git"   # per-kind remote
```

Without kinds, `wp repo add` has nothing to create and `wp project check` skips the
layout; without `init`, `wp project new` only creates `workspace/.wp.yaml`.
Complete, commented examples: [`examples/config.yaml`](examples/config.yaml)
and [`examples/workspace/.wp.yaml`](examples/workspace/.wp.yaml).

`template_dirs` and `ignore` are concatenated (workspace first). Remote
patterns take `{project}`, `{kind}` and `{name}` (required) and cannot
contain spaces. For `wp oa`, `$WP_AGENT` (a name or a command), `-a <name>` and
`-x <command>` override the configured agent.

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
refreshed only by `wp template update`; `wp template list` shows which are
cached. A template repository's `.git` is never copied. Local directories
are written `./dir`, `../dir`, `/dir` or `~/dir`.

wp ships no template. [`examples/templates`](examples/templates) has one per
example kind plus `workspace`, the skeleton of `wp project new`;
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
