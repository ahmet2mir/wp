# wp

`wp` manages **project workspaces**: one git superproject that pins every
repository of a project as a submodule, with a fixed layout, agent
instructions, and scaffold templates for new repositories.

```
~/workspaces/projects/<project>/
├── config/  private/  tests/  trash/    private: never shown to agents
└── workspace/                           git superproject, agents start here
    ├── .wp.yaml                         manifest: kinds, templates, remotes
    ├── AGENT.md                         agent instructions (CLAUDE.md imports it)
    ├── CLAUDE.md                        "@AGENT.md"
    ├── .commits/                        prepared commit messages (git-ignored)
    ├── .claude/settings.json            denies ../config, ../private, ...
    ├── code/                            source code
    ├── deploy/
    │   ├── envs/                        deployments, one directory per environment
    │   ├── terraform/                   Terraform/OpenTofu stacks
    │   ├── packages/                    OS packages
    │   ├── images/                      container images
    │   ├── charts/                      Helm charts
    │   └── puppet/                      Puppet modules
    ├── ci/                              CI/CD pipelines and components
    ├── docs/                            documentation
    └── bin/                             workspace scripts
```

## Install

```sh
make install          # ~/.local/bin/wp
source <(wp completion bash)
```

## Usage

```sh
wp o infrapi                             # cd into the project workspace (see Shell integration)
wp oa infrapi                            # run the agent (claude) in it, the former :pc
wp oa infrapi -- --continue              # arguments for the agent
wp oa infrapi -a codex   wp oa infrapi -x codex
wp projects

wp init infrapi                          # ~/workspaces/projects/infrapi ($WP_ROOT)
cd ~/workspaces/projects/infrapi/workspace

wp add code gateway --url git@gitlab.example.com:infrapi/gateway.git   # existing repository
wp add chart gateway                     # new repository from the chart template
wp add code tool -t go --set goVersion=1.25 -y
wp add package gateway --empty           # new, empty repository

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

Agents write one message per repository in `.commits/`, named after the
repository path (`/` becomes `-`):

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
`wp o <project>` starts a sub-shell in the workspace. Add the `wp`
function to your shell rc for a real `cd`:

```sh
# ~/.bashrc or ~/.zshrc
eval "$(wp shell)"
source <(wp completion bash)     # also completes the function
```

`wp o` replaces `:p`, `wp oa` replaces `:pc`, and
`wp init <project> && wp oa <project>` replaces `:pcn`.

## Commands

| Command | What it does |
|---|---|
| `wp init [project\|path]` | Create a project: private folders, workspace skeleton (`_workspace` template), `git init`. On an existing project only missing files are written. |
| `wp add <kind> <name>` | `--url`: `git submodule add` an existing repository. Otherwise scaffold the kind template (or `-t`, or `--empty`), `git init`, initial commit, set origin from the remote pattern and register the submodule. |
| `wp mv <repo> <kind>[/<name>]` | Move a submodule into the directory of a kind (`git mv`, `.gitmodules` updated, staged): fixes `layout` warnings. |
| `wp adopt [path...]` | Register nested plain clones as submodules (`--absorb` moves their `.git` into the workspace). |
| `wp check` | Like `check-repo`: orphan repositories, missing submodules, URL mismatches, dirty trees, ahead/behind/diverged, no upstream, layout. `--json`, `--strict`. Exit 1 on errors. |
| `wp sync` | Fast-forward the workspace, clone missing submodules on their branch, fetch and fast-forward clean repositories. Never resets anything. |
| `wp open <project>` / `wp o` | Go to the project workspace: a real `cd` with the `wp shell` function, a sub-shell otherwise. `--path` prints the directory. |
| `wp open-agent <project>` / `wp oa` | `cd` into the workspace and `exec` the agent (`claude` by default, see configuration), after a one-line `wp check` summary. |
| `wp shell` | Print the bash/zsh `wp` function that makes `wp o` change the current directory. |
| `wp projects` | List the projects of the root directory. |
| `wp deps [repo...]` | Update dependencies per technology: Go (`go get -u -t ./...`, `go mod tidy`, `go mod vendor` when vendored) for every `go.mod`. `--check` lists updates, `--patch`, `--test`. Writes the commit message to `.commits/<repo>.txt` (or appends to the pending one; `--no-message`). Skips modules whose `go.mod`/`go.sum` are dirty. |
| `wp commit [repo...]` / `wp c` | For each message in `.commits/`: `git add -A`, `git commit -F`, then remove the message (kept on failure). In a repository: that one only (like `git cmi`); at the root: all, the workspace last. `-n` lists, `-e` edits. |
| `wp foreach -- cmd` | Run a command in every repository (`-k kind`). |
| `wp list`, `wp templates`, `wp path`, `wp agent` | Inspect; `wp agent` refreshes the repository table of `AGENT.md`. |

## Migrating an existing project

```sh
cd ~/workspaces/projects/infrapi/workspace
wp init            # adds .wp.yaml, AGENT.md, ... without touching existing files
wp check           # plain clones show up as "orphan"
wp adopt --absorb  # they become submodules
git commit -m "chore: track repositories as submodules"
```

Each kind is a directory of repositories: `wp check` reports a repository
outside them (`layout`) with the fix:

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

1. built-in defaults: branch `main`, the standard kinds, agent `claude`;
2. **`~/.config/wp/config.yaml`** (`$WP_CONFIG`), shared by every project;
3. the **`.wp.yaml`** of a workspace, which overrides it for that project.

`wp config` prints the effective result for the current directory,
`wp config init` writes a commented user config, `wp config edit` opens it.

```yaml
# ~/.config/wp/config.yaml
root: ~/workspaces/projects                             # $WP_ROOT wins
agent: claude-code -s                                   # run by `wp oa <project>`
agents:                                                 # `wp oa <project> -a <name>`
  codex: codex
  shell: [bash, -l]
remote: "git@gitlab.example.com:{project}/{name}.git"   # origin of new repositories
branch: main
template_dirs: [~/src/wp-templates]                     # relative to this file or absolute
kinds:                                                  # replaces the built-in kinds
  code:   {path: code}
  deploy: {path: deploy/envs, template: deploy}
  chart:  {path: deploy/charts, template: chart}
  # ...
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

Complete, commented examples: [`examples/config.yaml`](examples/config.yaml),
[`examples/workspace/.wp.yaml`](examples/workspace/.wp.yaml); the built-in
[`terraform`](assets/templates/terraform) template uses every template
feature.

`template_dirs` and `ignore` are concatenated (workspace first). Remote
patterns take `{project}`, `{kind}` and `{name}` and cannot contain spaces.
For `wp oa`, `$WP_AGENT`, `-a <name>` and `-x <command>` override the
configured agent.

## Templates

Searched in order, first match wins:

1. `template_dirs` (of `.wp.yaml`, then of the user config)
2. `<workspace>/.wp/templates/<name>/`
3. `~/.config/wp/templates/<name>/` (`$WP_TEMPLATES`)
4. built-in: `chart`, `deploy`, `terraform`, `image`, `puppet`, `ci`, `docs`, `go`, and `_workspace` (the `wp init` skeleton)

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

To customise the workspace skeleton, copy `assets/templates/_workspace` to
`~/.config/wp/templates/_workspace` and edit it.

## Development

```sh
make test lint build
```

## License

[MIT](LICENSE)
