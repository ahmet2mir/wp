# Examples

wp ships no structure and no template: your configuration defines them.
This directory is a complete, working starting point. The test suite loads
and renders all of it (`internal/cli/examples_test.go`), so it stays valid.

| Path | Install as | Shows |
|---|---|---|
| [`config.yaml`](config.yaml) | `~/.config/wp/config.yaml` | every user setting: root, `init` (dirs and workspace template), agents, remote patterns (global and per kind), branch, template dirs, `agent_file`, `commits_dir`, ignores, kinds |
| [`workspace/.wp.yaml`](workspace/.wp.yaml) | `<project>/workspace/.wp.yaml` | a workspace overriding the user config: scalars, merged kinds, extra template dirs and ignores |
| [`templates/`](templates) | `~/.config/wp/templates/` | one template per kind of `config.yaml`, and `workspace`, the skeleton `wp project new` renders (AGENT.md, CLAUDE.md, `.claude/settings.json`, `.gitignore`, README) |

[`templates/terraform`](templates/terraform) uses every template feature:
all question types, `help`, `required`, `when`, computed defaults, `repeat`
per environment, conditional files and functions. Start your own from it.

Adopt everything:

```sh
cp examples/config.yaml ~/.config/wp/config.yaml
mkdir -p ~/.config/wp/templates && cp -r examples/templates/* ~/.config/wp/templates/
```

Or try it without touching your setup:

```sh
export WP_CONFIG=$PWD/examples/config.yaml WP_TEMPLATES=$PWD/examples/templates
wp config
wp template list
wp project new demo && cd ~/workspaces/projects/demo/workspace
wp repo add terraform network --set environments=dev,prod
```
