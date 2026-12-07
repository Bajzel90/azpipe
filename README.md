# azpipe

A terminal UI and CLI for Azure DevOps pipelines. Browse runs, inspect stages and task logs, trigger pipelines and presets, rerun stages, and export logs without leaving the terminal.

## Requirements

- Azure CLI (`az`) authenticated to an account with access to the target Azure DevOps organization and project.
- `fzf` on `PATH` for TUI search.
- An ANSI-capable terminal.
- Go version specified in `go.mod` when building from source.

## Install from source

```sh
az login
go build -o azpipe .
./azpipe --help
```

Prebuilt archives are available under [GitHub Releases](https://github.com/Bajzel90/azpipe/releases) once the first release is published.

## Configure

```sh
mkdir -p ~/.config/azpipe
cp config.example.yaml ~/.config/azpipe/config.yaml
```

Edit `~/.config/azpipe/config.yaml` and set your Azure DevOps `organization`, `project`, and either `pipelines` (IDs) or `rootFolder` for TUI discovery. Configure optional presets there. Use `keymap.example.yaml` as a starting point for `~/.config/azpipe/keymap.yaml` if you want custom bindings.

CLI `--org` and `--project` override the corresponding local settings. Do not commit your local configuration or exported logs.

## Usage

```sh
./azpipe tui
./azpipe 123 --org your-organization --project your-project --branch main --stages Dev --follow
./azpipe follow 456 --org your-organization --project your-project
./azpipe watch 456 --org your-organization --project your-project --interval 5
./azpipe status 456 --org your-organization --project your-project
./azpipe steps 456 --org your-organization --project your-project
./azpipe logs 456 15 --org your-organization --project your-project
./azpipe preset run "Example DEV" --stages Dev
```

Replace numeric IDs and example names with your own. `follow` and `--follow` stream logs over SignalR; `watch` polls run status over REST.

### TUI

Four panels: **Pipelines**, **Runs**, **Stages/Jobs/Tasks**, and **Stage Logs**.

- `1`–`4` or `Tab` / `Shift+Tab`: switch panels; arrows or `j` / `k`: navigate.
- `/`: search; `[` / `]`: switch views; `p`: presets.
- `r`: prepare a rerun; `c`: confirm cancellation of a run or stage.
- `e`: export selected logs; `o`: open Azure DevOps; `f`: jump to an active or failed task.
- `Ctrl+R`: refresh; `a`: toggle auto-refresh; `?`: help; `q`: quit.

Preset parameter editing preserves the original type: Enter toggles booleans, edits strings and numbers in a single line, or opens a multiline YAML editor for lists, objects and multiline strings. In the multiline editor, use `Ctrl+S` to apply and `Esc` to discard changes.

**Production safety:** Selected stage IDs containing `prod` require typing `RUN-PROD` before rerun or preset queueing. This is a UI confirmation, not an authorization boundary. Verify the target pipeline, branch and stages before triggering a run.

## Limitations and security

- Reruns load the branch and template parameters but **do not restore the original commit or variables**. Select stages explicitly.
- Azure DevOps SignalR transport is undocumented and may change. The use of `connectionData.instanceId` as a context token and the project ID as route scope is based on observed behavior, not a documented API contract.
- Logs and pipeline parameters can contain sensitive information. Review exports before sharing.

## Development

Format changed Go files with `gofumpt` and `goimports`. Before opening a PR, run:

```sh
go test -count=1 ./...
go test -race ./...
go vet ./...
go build ./...
```

Release maintainers can also validate packaging with `goreleaser check` and `goreleaser release --snapshot --clean`.

## License

MIT. See [LICENSE](LICENSE).
