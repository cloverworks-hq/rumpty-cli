# rumpty-cli

Manage workspaces, VMs, and storage on [Rumpty Cloud](https://rumptycloud.com) from your terminal.

![rumpty listing workspaces and VMs, starting a VM and exposing it on a public URL](docs/demo.gif)

## Install

Install the latest release with the install script:

```sh
curl -fsSL https://get.rumptycloud.com | sh
```

The script downloads the release for your OS and architecture, verifies its checksum, and installs the `rumpty` binary to `/usr/local/bin` (falling back to `~/.local/bin` when that directory is not writable). It stops if the checksum is missing or does not match. If [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is installed, it also verifies the release signature and stops if the signature is missing or invalid.

Optional overrides:

```sh
# Install a specific version
curl -fsSL https://get.rumptycloud.com | RUMPTY_VERSION=v0.0.6 sh

# Install to a custom directory
curl -fsSL https://get.rumptycloud.com | RUMPTY_INSTALL_DIR="$HOME/.local/bin" sh
```

Verify the install:

```sh
rumpty --version
```

### Updates

Once a day, `rumpty` checks GitHub for a newer release and prints a one-line notice when it finds one. The notice only appears in a terminal, never in pipes, scripts or CI. Set `RUMPTY_NO_UPDATE_NOTIFIER=1` to turn it off.

To check at any time, run `rumpty version --check`. It prints your version and whether a newer release is available, even when the daily notice is turned off. If the check fails, for example because of a network error, it reports why and still exits with code 0. For scripts, `rumpty version -o json` prints the version and commit, and `rumpty version --check -o json` adds `latest` and `update_available` (left out for a development build, which can't be compared with a release), or an `error` field when the check fails.

### Verify a release

Releases from v0.0.8 on are signed by this repository's release workflow and come with build provenance and an SBOM for each archive. To check a download by hand, fetch the archive, `rumpty-cli_<version>_checksums.txt` and `rumpty-cli_<version>_checksums.txt.sigstore.json` from the [release page](https://github.com/cloverworks-hq/rumpty-cli/releases), then:

```sh
VERSION=0.0.12

# 1. The checksums file was signed by the release workflow for this tag
cosign verify-blob \
  --bundle "rumpty-cli_${VERSION}_checksums.txt.sigstore.json" \
  --certificate-identity "https://github.com/cloverworks-hq/rumpty-cli/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  "rumpty-cli_${VERSION}_checksums.txt"

# 2. The archive matches the signed checksum
sha256sum --ignore-missing -c "rumpty-cli_${VERSION}_checksums.txt"   # macOS: shasum -a 256 --ignore-missing -c ...
```

Or check where an archive was built with the GitHub CLI:

```sh
gh attestation verify "rumpty-cli_${VERSION}_darwin_arm64.tar.gz" --repo cloverworks-hq/rumpty-cli
```

Releases v0.0.8 to v0.0.11 were signed before the organisation was renamed, so use `Sanmo-Labs/rumpty-cli` in the certificate identity for those.

Each archive's SBOM is published next to it as `<archive>.sbom.json` (SPDX).

## Quick Start

Sign in through your browser (stores a session for later commands):

```sh
rumpty login
```

The session, and the short-lived SSH keys `rumpty ssh` caches between runs, are stored in your OS keychain (macOS Keychain, Windows Credential Manager, or the Secret Service on Linux), with other settings in `~/.config/rumpty`. Without a keychain, as on most servers and CI runners, they are kept in `~/.config/rumpty` readable only by you. Set `RUMPTY_NO_KEYCHAIN=1` to always use the file.

For scripts and CI, pipe an API key to `rumpty login --token-stdin` or set `RUMPTY_API_KEY`.

Pick the workspace later commands use, so you don't need `--ws` every time:

```sh
rumpty workspaces use <slug>
```

SSH into a workspace VM:

```sh
rumpty ssh <vm>
```

Back up a local folder to object storage, or copy one file in either direction with `bucket cp` — the bucket is created automatically on first run, and repeat sync runs only transfer changes:

```sh
rumpty sync ~/sales-reports my-backups
```

Add `--watch` to keep syncing as files change, or `--daemon` to do the same in a background process (`rumpty sync status` / `rumpty sync stop` manage it). See the [docs](https://docs.rumptycloud.com/cli/introduction) for every command and flag.

## Commands

| Command | Description |
|---------|-------------|
| `login` / `logout` | Authenticate with Rumpty / remove the local session |
| `whoami` | Show the logged-in account |
| `ssh` | Open an SSH session to a workspace VM |
| `sync` | Sync a local folder to a bucket in object storage |
| `copy` (alias `cp`) | Copy files between your machine and a VM |
| `exec` | Run a non-interactive command on a VM |
| `port-forward` | Forward local ports to a VM until Ctrl-C, for databases or dev servers that are not public (`<local>:<remote>`, several allowed) |
| `expose` / `unexpose` | Add or remove a public URL for a VM service |
| `vm` | Manage workspace VMs: `ls`, `get`, `metrics` (supports `-o json`), `create`, `start`, `stop`, `reboot`, `delete` (asks you to type the VM name; `--yes` skips), `snapshot ls`, `snapshot create` (waits until ready), `snapshot rm` (asks first; `--yes` skips) |
| `vm resize <vm> --plan <plan>` | Move a VM to another plan and wait for it to finish; a running VM restarts. Asks to confirm; `--yes` skips it and is needed without a terminal. A plan with a smaller disk is refused |
| `vm snapshot restore <vm> <snapshot>` | Restore a VM's disk in place and wait for it to finish. Prompts for confirmation. Pass `--yes` to skip the prompt or run without a terminal. |
| `vm domain ls` | List a VM's custom domains and their verification status (supports `-o json`) |
| `vm domain add` | Add a custom domain to a VM and print the DNS records to create (supports `-o json`) |
| `vm domain verify` | Check a custom domain's DNS and put it live; lists the missing records if not ready |
| `vm domain rm` | Remove a custom domain from a VM (asks to confirm; `--yes` skips it) |
| `ops ls` | List recent operations (VM starts, deletes, domain changes) with status and age; `--limit`, `-o json` |
| `ops get` | Show one operation (supports `-o json`) |
| `plans` / `images` / `zones` | List the plans, OS images and zones to use with `vm create` |
| `load-balancer` (alias `lb`) | Put several VMs behind one HTTPS address: `ls`, `get`, `create`, `update`, `delete`, `add-target`, `remove-target` |
| `workspaces` | List workspaces you can access; `ws use <slug>` sets the default for commands run without `--ws` or `$RUMPTY_WORKSPACE` (`--clear` removes it), `ws current` shows which one is in effect |
| `mcp` | Show how to connect Cursor, Claude Code, VS Code and other AI clients to Rumpty MCP with browser sign-in (or an API key with `--api-key`); `mcp install <client>` writes the config for you |
| `billing` | Show your wallet balance and this cycle's usage (supports `-o json`); `billing invoices` lists your invoices; `billing invoices download <number>` saves one as a PDF (`--output` for a file or folder; `--force` replaces an existing file) |
| `audit ls` | Show the audit log, newest first, with `--action`, `--resource-type`, `--from`, `--to` and `--limit` filters; `--trail` shows every member's activity in a workspace (owner or admin); `-o json` for JSON |
| `ws members` | List a workspace's members and their roles; `-o json` for JSON |
| `ws invitations` | List or revoke pending workspace invitations |
| `db` | Manage databases: `create`, `ls`, `rm`, `info` (`--show-password`), `query` (SQL/Redis; `-o json`, `--redis-db`), `resize` and `rotate-password` (asks to confirm; `--yes` skips it) |
| `db plans` / `db versions` | List the database plans and engine versions to use with `db create`; `--engine` shows one engine, `-o json` for JSON |
| `db snapshot ls` | List a database's snapshots (supports `-o json`) |
| `db snapshot create` | Take a snapshot of a database and wait until it is ready (`--name` to set the name) |
| `db snapshot restore` | Restore a database from a snapshot, replacing its data (asks to confirm; `--yes` skips it) |
| `ssh-key` | List, add or remove SSH public keys. Use `ssh-key ls` to find key UIDs for `vm create`. |
| `api-key` | Create, list and revoke API keys |
| `bucket` | Manage buckets, objects and access keys: `create`, `rm`, `ls`, `objects`, `cp`, `rm-object`, `keys` |
| `firewall` | List (`ls`) policies and view (`get`) one with its rules and attachments; both support `-o json`. Also create and delete policies, and manage their rules and attachments |
| `volume` | List (`ls`) volumes with what each is attached to; view (`get`) one volume's details and disk usage; both support `-o json`. Also create, delete, attach and detach volumes |
| `k8s` | List (`ls`) clusters with status badges and a count in interactive terminals; view (`get`) cluster details; both support `-o json`. Also create and delete clusters and fetch kubeconfigs |
| `deploy [path]` | Deploy a local folder (default `.`) without git: packs it, uploads it and streams the build; see [Deploy a Folder](#deploy-a-folder) |
| `deploy` subcommands | List deployments (`ls`), show one with its recent runs and daily run counts (`get`, supports `-o json`) and list its runs (`runs`); show build logs or app output (`logs`, `-f`, `--app`); manage variables (`env ls/set/unset`); `redeploy`, `rollback` and `restart`; delete one (`rm`, asks to confirm; `--yes` skips it, `--detach`, `--json`) |
| `init [path]` | Write a starter `rumpty.toml`; see [Deploy settings in rumpty.toml](#deploy-settings-in-rumptytoml) |
| `config` | Check a `rumpty.toml` offline (`validate`) or write one from a deployment's current settings (`pull`) |
| `completion` | Generate shell autocompletion script |
| `version` | Show the CLI version; `--check` looks for a newer release; `-o json` for scripts |

Use `rumpty [command] --help` for details on any command.

## Deploy a Folder

Deploy the current folder, or another one, without pushing to git:

```sh
rumpty deploy
rumpty deploy ./api
```

The first deploy asks for a name, workspace, plan and port (Enter keeps the default shown), creates the app and saves the link in `.rumpty/project.json`. Later deploys from that folder go to the same app without asking. `--name`, `--plan`, `--port` and `--ws` skip their question and `--yes` accepts the defaults. Without a terminal, `--plan` is required. `--deployment <name>` deploys to another existing deployment instead of the linked one.

What gets uploaded:

- Files matched by `.rumptyignore` are left out. Without one, the folder's `.gitignore` files are used, including ones in subfolders. Both use gitignore syntax: `*`, `?`, `[a-z]` and `**` wildcards, a leading `/` to match from the file's folder only, a trailing `/` to match folders only, `!` to include a file again (not inside a folder that is left out) and `#` comments. Ignore files in folders above the one being deployed are not read.
- `.git`, `node_modules` and `.rumpty` are always left out.
- Files that look like secrets (`.env*` other than `.env.example` and `.env.sample`, `*.pem`, `*.key`, `id_rsa*`, `id_ed25519*`, `.aws/credentials`, an `.npmrc` with an `_authToken`) stop the deploy. Leave them out with an ignore file, or pass `--include-secrets`.
- Symbolic links are kept when they point inside the folder; others are skipped with a warning.
- The packed folder can be at most 250 MiB and 100,000 files.

`--dry-run` lists the files that would be uploaded and their total size. `--detach` returns once the deploy has started, `--message` saves a note with the run, and `--json` prints the deployment, run, URL and uploaded source as JSON. Ctrl-C while the build streams stops watching; the deploy keeps going.

A folder named like a `deploy` subcommand, such as `logs` or `diff`, is deployed with `rumpty deploy ./logs`.

`rumpty deploy diff [path]` shows what a deploy would change before you run it: it compares the files `rumpty deploy` would upload (same ignore rules and secret check) with the source of the deployment's live run, then lists what `rumpty.toml` would change in its settings (`port: 8080 → 3000`). `--stat` and `--name-only` shorten the output, `--json` prints the changed files with their status and line counts, and `--exit-code` exits 1 when there are differences and 2 when it can't compare. Binary files and files over 1 MiB are listed without contents. Reading the live source needs permission to read the deployment's secrets; without it only the settings are compared (and `--exit-code` exits 2). On a terminal the output goes through `$RUMPTY_PAGER`, `$PAGER` or `less` (`--no-pager` turns it off). For an app built from git it prints the live commit and a GitHub compare link.

### Deploy settings in rumpty.toml

A [`rumpty.toml`](docs/rumpty-toml.md) at the top of the folder keeps the app's settings next to its code:

```sh
rumpty init                      # write a starter file (--force replaces one)
rumpty config validate           # check it offline; exits 1 with each problem and its line
rumpty config pull               # write it from the linked deployment (--deployment, --include-env, - for stdout)
```

`rumpty deploy` checks the file before uploading anything and stops on any problem. Then it saves the settings the file sets, and only those, plus its `[env]` variables as plain (not secret) variables, and deploys. It prints what it applied, for example `Applied rumpty.toml: port, start command, health path, scale, 2 env vars`; `--json` adds it under `rumpty_toml`. A new deployment takes its port from the file instead of asking. If the server refuses a value, nothing is deployed. `--dry-run` shows what the file would change without changing anything.

## Expose a VM Service

Expose a service running inside a VM with a public HTTPS URL:

```sh
rumpty expose <vm> --port <port> --name <name>
```

List exposed URLs for a VM:

```sh
rumpty vm expose ls <vm>
```

Remove an exposed URL:

```sh
rumpty unexpose <vm> --name <name>
```

The service inside the VM must listen on `0.0.0.0:<port>` so the VM network can reach it. A service bound only to `127.0.0.1:<port>` accepts connections from inside the VM itself, but not from the Rumpty HTTP route.

## Load Balancers

Spread HTTPS traffic across 1 to 10 VMs behind one address. Each load balancer costs $2/month, billed hourly until you delete it.

```sh
rumpty lb create web --vm web-1 --vm web-2 --port 8080 --health-path /healthz
rumpty lb ls
rumpty lb get web
rumpty lb add-target web web-3
rumpty lb remove-target web web-1
rumpty lb update web --sticky --allow 203.0.113.0/24
rumpty lb delete web
```

Use `--protocol grpc` for gRPC services; gRPC load balancers use TCP health checks. Every command waits until the change is live.

## Shell Completion

`rumpty` ships completion for subcommands and flags, plus dynamic completion of
live VM names and workspace slugs (`rumpty ssh <TAB>`, `rumpty vm stop <TAB>`,
`rumpty --ws <TAB>`).

Generate and install the completion script for your shell:

```sh
mkdir -p ~/.oh-my-zsh/completions
rumpty completion zsh > ~/.oh-my-zsh/completions/_rumpty
rm -f ~/.zcompdump*   # bust the completion cache once after adding a new script

rumpty completion zsh > "${fpath[1]}/_rumpty"

rumpty completion bash | sudo tee /etc/bash_completion.d/rumpty > /dev/null

rumpty completion fish > ~/.config/fish/completions/rumpty.fish
```

Restart your shell (or `exec zsh`) afterwards. Run `rumpty completion --help`
for per-shell details.

Dynamic VM/workspace completion calls the Rumpty API as you press `<TAB>`, so it
requires authentication (`rumpty login` or `$RUMPTY_API_KEY`). VM-name
completion also needs a workspace: it uses `--ws`/`--workspace`,
`$RUMPTY_WORKSPACE`, or your default workspace when none is set. If the API is
unreachable, completion fails quietly (no suggestions) instead of blocking the
prompt.

## Community

Questions, ideas or want to chat with the team and other users? Join us on [Discord](https://discord.gg/BnFdQrMBhC).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to build, test and send a pull request. Report security problems privately as described in [SECURITY.md](SECURITY.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
