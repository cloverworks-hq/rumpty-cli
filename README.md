# rumpty-cli

Manage workspaces, VMs, deployments and storage on [Rumpty Cloud](https://rumptycloud.com) from your terminal.

![rumpty listing workspaces and VMs, starting a VM and exposing it on a public URL](docs/demo.gif)

## Install

```sh
curl -fsSL https://get.rumptycloud.com | sh
```

The script installs the `rumpty` binary for your OS and architecture after checking its checksum, and its signature when [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is installed. See the [install docs](https://rumptycloud.com/docs/cli/introduction#install) to pick a version or folder.

On Windows, run this in PowerShell:

```powershell
irm https://github.com/cloverworks-hq/rumpty-cli/releases/latest/download/install.ps1 | iex
```

It installs `rumpty.exe` to `%LOCALAPPDATA%\Programs\rumpty` after checking its checksum (and signature, with cosign), and adds that folder to your user Path. Set `RUMPTY_INSTALL_DIR` or `RUMPTY_VERSION` first to pick another folder or version.

## Quick start

Sign in through your browser, then pick the workspace later commands use:

```sh
rumpty login
rumpty workspaces use <slug>
```

For scripts and CI, pipe an API key to `rumpty login --token-stdin` or set `RUMPTY_API_KEY`.

See what you can run and what it costs, in your billing currency: `rumpty plans` lists VM, app and database plans (`--type vm|app|db` for one kind).

Create a VM and open a shell on it (`rumpty plans`, `rumpty images` and `rumpty ssh-key ls` list the values to use):

```sh
rumpty vm create web-1 --plan <plan> --image <image> --ssh-key <key> --wait
rumpty ssh web-1
```

Deploy the current folder, without git:

```sh
rumpty deploy
```

The first deploy asks for a name, workspace, plan and port, then links the folder to the app so later deploys go straight to it.

Use `rumpty [command] --help` for details on any command.

## Documentation

The full guide is at [rumptycloud.com/docs](https://rumptycloud.com/docs/getting-started/introduction):

- [Install](https://rumptycloud.com/docs/cli/introduction#install)
- [All commands and global flags](https://rumptycloud.com/docs/cli/introduction#available-commands)
- [Login, API keys and where the session is stored](https://rumptycloud.com/docs/cli/login)
- [Workspaces and the default workspace](https://rumptycloud.com/docs/cli/workspaces)
- [VMs](https://rumptycloud.com/docs/cli/vm), [SSH](https://rumptycloud.com/docs/cli/ssh) and [exposing a VM service](https://rumptycloud.com/docs/cli/expose)
- [Deploy from a folder](https://rumptycloud.com/docs/deployments/create-a-deployment) and [manage deployments](https://rumptycloud.com/docs/deployments/introduction)
- [Settings in rumpty.toml](https://github.com/cloverworks-hq/rumpty-cli/blob/master/docs/rumpty-toml.md)
- [Sync a folder to a bucket](https://rumptycloud.com/docs/cli/sync)
- [Load balancers](https://rumptycloud.com/docs/cli/introduction#available-commands)
- [Connect an AI client with MCP](https://rumptycloud.com/docs/mcp/introduction)
- [Shell completion](https://rumptycloud.com/docs/cli/introduction#shell-completion)

## Community

Questions, ideas or want to chat with the team and other users? Join us on [Discord](https://discord.gg/BnFdQrMBhC).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to build, test and send a pull request. Report security problems privately as described in [SECURITY.md](SECURITY.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
