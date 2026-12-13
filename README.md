# azpipe

A terminal UI and CLI for Azure DevOps pipelines. Browse pipelines and runs, inspect stages and logs, queue presets, rerun stages and export logs.

## Requirements

- Azure CLI (`az`) with access to your Azure DevOps organization and project (`az login`).
- `fzf` on `PATH` for TUI search; an ANSI-capable terminal.
- Go version from `go.mod` when building from source.

## Install

Download a binary from [Releases](https://github.com/Bajzel90/azpipe/releases), or build from source:

```sh
go build -o azpipe .
./azpipe --help
```

## Configure

Copy the example and replace the placeholders:

```sh
mkdir -p ~/.config/azpipe
cp config.example.yaml ~/.config/azpipe/config.yaml
```

Example `~/.config/azpipe/config.yaml`:

```yaml
organization: example-org
project: example-project
pipelines: [123, 456]
# rootFolder: TeamPipelines

refresh:
  pipelines: 0
  runs: 3
  tasks: 0

presets:
  - name: Deploy DEV
    pipeline: 123
    branch: master
    stages: [Build, Dev, Prod]
    selectedStages: [Dev]
    parameters:
      environment: DEV
      dryRun: true
      retryCount: 2
    variables:
      releaseLabel: example

logs:
  downloadDir: ~/Downloads/azpipe

tui:
  leftWidthPercent: 30
```

All IDs, names and values above are examples. Preset stage names and template parameter names must match your actual Azure DevOps pipeline.

### Configuration reference

| Key                    | Purpose                                                                                           |
| ---------------------- | ------------------------------------------------------------------------------------------------- |
| `organization`         | Azure DevOps organization name.                                                                   |
| `project`              | Project name within that organization.                                                            |
| `pipelines`            | Explicit list of pipeline IDs to show in the TUI. IDs must be positive.                           |
| `rootFolder`           | Azure DevOps pipeline folder used for discovery when an explicit pipeline list is not configured. |
| `refresh.pipelines`    | Pipeline panel refresh interval in seconds; `0` disables automatic refresh.                       |
| `refresh.runs`         | Run panel refresh interval in seconds; `0` disables automatic refresh.                            |
| `refresh.tasks`        | Task panel refresh interval in seconds; `0` disables automatic refresh.                           |
| `logs.downloadDir`     | Directory for exported logs. Review exports before sharing.                                       |
| `tui.leftWidthPercent` | Width of left-side panels, from `20` to `70` percent; `0` uses the application default.           |
| `presets`              | List of named pipeline configurations, described below.                                           |

### Preset fields

| Key              | Purpose                                                                                                                            |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `name`           | Unique preset name used by `azpipe preset run`.                                                                                    |
| `pipeline`       | Positive Azure DevOps pipeline ID to queue.                                                                                        |
| `branch`         | Git branch to run; defaults to `master` if omitted.                                                                                |
| `stages`         | Available stage IDs for this preset; at least one is required.                                                                     |
| `selectedStages` | Stages to queue by default. If omitted, all entries from `stages` are selected. An explicit empty list is invalid.                 |
| `parameters`     | Pipeline template parameters. Values can be strings, numbers, booleans, lists or objects; names and types must match the pipeline. |
| `variables`      | String-valued pipeline variables supplied to the run. Avoid storing secrets in this file.                                          |

Stage IDs are case-sensitive. A selected stage ID containing `prod` triggers a `RUN-PROD` confirmation; this is a UI safety check, not authorization.

For complex parameters, YAML lists and objects are supported:

```yaml
presets:
  - name: Multi-environment deployment
    pipeline: 456
    branch: master
    stages: [Dev, Prod]
    selectedStages: [Dev]
    parameters:
      environments:
        - name: DEV
          region: example-region
        - name: PROD
          region: another-region
```

If your pipeline expects **a string containing YAML**, use a block scalar instead of a YAML list. The editor preserves the original parameter type:

```yaml
parameters:
  environments: |
    - name: DEV
      region: example-region
    - name: PROD
      region: another-region
```

Custom key bindings are optional. Copy `keymap.example.yaml` to `~/.config/azpipe/keymap.yaml` and edit the actions shown in that file. Unspecified actions retain their defaults.

## Usage

Commands below use illustrative pipeline, run and task IDs. `--org` and `--project` override the corresponding values in the local config.

| Command                                              | What it does                                                         |
| ---------------------------------------------------- | -------------------------------------------------------------------- |
| `./azpipe tui`                                       | Open the interactive pipeline browser.                               |
| `./azpipe 123 --branch master --stages Dev --follow` | Queue pipeline `123` for the specified branch/stage and follow logs. |
| `./azpipe status 456`                                | Print the status of run `456`.                                       |
| `./azpipe steps 456`                                 | List steps/tasks for run `456`.                                      |
| `./azpipe logs 456 15`                               | Fetch logs for task `15` in run `456`.                               |
| `./azpipe follow 456`                                | Follow live logs for run `456` using SignalR.                        |
| `./azpipe watch 456 --interval 5`                    | Poll run status every 5 seconds using REST.                          |
| `./azpipe preset run "Deploy DEV" --stages Dev`      | Queue a configured preset, selecting its `Dev` stage.                |

For example, without a config file you can supply connection details explicitly:

```sh
./azpipe status 456 --org example-org --project example-project
```

To queue a run with template parameters, see `./azpipe --help` for the supported flags and syntax.

### TUI controls

Four panels: **Pipelines**, **Runs**, **Stages/Jobs/Tasks**, and **Stage Logs**.

- `1`–`4`, `Tab` / `Shift+Tab`: switch panels; arrows or `j` / `k`: navigate.
- `/`: search; `[` / `]`: switch views; `p`: open presets.
- `r`: prepare a rerun; `c`: request run/stage cancellation.
- `e`: export selected logs; `o`: open Azure DevOps; `f`: jump to an active or failed task.
- `Ctrl+R`: refresh; `a`: toggle auto-refresh; `?`: help; `q`: quit.

Preset parameter editing follows the original value type: Enter toggles booleans, opens single-line editing for strings/numbers, or opens a multiline YAML editor for lists, objects and multiline strings. Enter applies single-line edits; `Ctrl+S` applies multiline edits; `Esc` cancels.

## Limitations and security

- Reruns load the branch and template parameters but **do not restore the original commit or variables**. Select stages explicitly.
- SignalR uses undocumented Azure DevOps behavior and may break if the service changes. `connectionData.instanceId` as context token and project ID as route scope are based on observation, not a documented API contract.
- Pipeline parameters and exported logs can contain sensitive information. Do not commit local configuration or share logs without review.

## Development

Format changed Go files with `gofumpt` and `goimports`. Run before committing:

```sh
go test -count=1 ./...
go test -race ./...
go vet ./...
go build ./...
```

## License

MIT. See [LICENSE](LICENSE).
