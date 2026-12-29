# Examples

Complete, commented examples of every wp configuration file. They are
loaded by the test suite (`internal/cli/examples_test.go`), so they stay valid.

| File | Installed as | Shows |
|---|---|---|
| [`config.yaml`](config.yaml) | `~/.config/wp/config.yaml` | every user setting: root, agents, remote patterns (global and per kind), branch, template dirs, ignores, kinds |
| [`workspace/.wp.yaml`](workspace/.wp.yaml) | `<project>/workspace/.wp.yaml` | a workspace overriding the user config: scalars, merged kinds, extra template dirs and ignores |
| [`../assets/templates/terraform/`](../assets/templates/terraform) | built-in (`wp add terraform <name>`) | the template using every feature: all question types, `help`, `required`, `when`, computed defaults, `repeat` per environment, conditional files, functions; copy it to `~/.config/wp/templates/<name>` to start your own |

Try them without touching your setup:

```sh
export WP_CONFIG=$PWD/examples/config.yaml
wp config                         # effective settings
wp templates terraform            # questions of the example template
wp init demo && cd ~/workspaces/projects/demo/workspace
wp add terraform network --set environments=dev,prod
```
