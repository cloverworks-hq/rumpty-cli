# rumpty.toml

The settings reference now lives on the docs site: [Settings in rumpty.toml](https://docs.rumptycloud.com/deployments/rumpty-toml).

`rumpty.toml` is an optional file at the top of your repository that keeps your app's deploy settings next to its code. Every field is optional: leave a field out to keep the value set in the console.

```toml
root = "apps/api"

[build]
method     = "dockerfile"
command    = "npm run build"
dockerfile = "Dockerfile"

[run]
command = "node dist/server.js"
port    = 8080

[health]
path = "/healthz"

[scale]
min_instances = 1
max_instances = 3
requests_per_second_per_instance = 100
sleep_when_idle_minutes = 10

[env]
NODE_ENV = "production"
```

## Fields

| Field | Type | Rules |
|---|---|---|
| `root` | string | Folder to build and run, relative to the repository root. A clean relative path: no leading `/`, no `..`, no `./`, no trailing `/`, forward slashes only. Must come before the first `[section]`. |
| `build.method` | string | `"auto"` (detect the language and build it) or `"dockerfile"`. |
| `build.command` | string | Build command. |
| `build.dockerfile` | string | Path to the Dockerfile, relative to `root`, same path rules as `root`. Only allowed together with `method = "dockerfile"`. |
| `run.command` | string | Command that starts the app. |
| `run.port` | integer | Port the app listens on, 1 to 65535. |
| `health.path` | string | Health check path. Starts with `/`, no spaces. |
| `scale.min_instances` | integer | At least 1. |
| `scale.max_instances` | integer | At least 1 and at least `min_instances`. |
| `scale.requests_per_second_per_instance` | integer | 1 to 10000. A new instance is added when each instance gets more than this. Needs `max_instances` above 1 in the same file. |
| `scale.sleep_when_idle_minutes` | integer | 1 to 1440. The app sleeps to 0 instances after this many idle minutes and wakes on the next request. Can't be combined with `min_instances` above 1. |
| `env.NAME` | string | Environment variables. See below. |

Strings must not be empty; leave a field out instead. Numbers must not be quoted (`port = 8080`, not `port = "8080"`).

This file only checks the shape of each value. The server may still refuse values your plan or app can't use: for example more instances than your plan allows, or more than one instance on the Free plan (which always sleeps when idle) or for an app with a volume. Each running instance is billed at the plan rate.

## Environment variables

- Values must be strings: write `WORKERS = "4"`, not `WORKERS = 4`.
- Names use letters, digits and `_`, and don't start with a digit.
- Names starting with `RUMPTY_` are reserved.
- Names that look like secrets are rejected: names ending in `_KEY`, `_KEY_ID`, `_SECRET` or `_TOKEN`, or containing `PASSWORD`, `PASSWD`, `PRIVATE_KEY`, `CREDENTIALS`, `API_KEY`, `APIKEY` or `ACCESS_KEY`. Don't commit secrets: set them with `rumpty deploy env set`, which stores new variables as secret.
- Names meant to be public are always allowed: names starting with `NEXT_PUBLIC_`, `VITE_`, `PUBLIC_`, `EXPO_PUBLIC_`, `NUXT_PUBLIC_`, `GATSBY_` or `REACT_APP_`, names containing `PUBLISHABLE`, and names ending in `_PUBLIC_KEY`. A public name that still contains `PASSWORD`, `PASSWD`, `SECRET`, `PRIVATE_KEY` or `CREDENTIALS` is rejected, because it would be exposed in browser code. These values usually end up in browser code, so only put values here that are safe to publish.
- At most 200 variables, each value at most 32 KiB.

## How the file and the console work together

- **The file wins while a field is present.** A field set in `rumpty.toml` is locked in the console and updated from the file on each deploy.
- **Removing a field unlocks it and keeps its last value.** It doesn't reset to a default; change it in the console from then on.
- **Env vars from the file are managed by the file.** The CLI does not yet remove ones deleted from `[env]`; see [Applying the file](#applying-the-file).
- **Env vars set in the console are untouched.** The file only adds and changes the variables it manages.

## Not in rumpty.toml

These stay in the console or CLI on purpose: plan, volumes, domains, auto-deploy and preview settings, and secrets.

## Errors

Problems are reported with the line they are on, all at once, sorted by line:

```text
rumpty.toml:6: run.port must be an integer, not a string; remove the quotes
rumpty.toml:9: unknown key "methd" in [build]; did you mean "method"?
rumpty.toml:12: API_KEY looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret
```

Unknown keys and sections are errors. The file can be at most 64 KiB, with at most 1000 keys.

## Applying the file

`rumpty deploy` reads the file at the top of the folder it deploys. It stops before uploading anything if the file has a problem, then saves the fields the file sets on the deployment, sets each `[env]` variable as a plain (not secret) variable when its value differs, and deploys. A variable that is a secret on the deployment is left as it is. The CLI only adds and changes variables; it does not yet remove ones deleted from `[env]`. `rumpty deploy --dry-run` shows what would be applied.

On a server too old to support `build.method` and `build.dockerfile`, `rumpty deploy` skips them and warns. `rumpty config pull` writes `method = "dockerfile"` for a Dockerfile build, plus `dockerfile` when the path is not `Dockerfile`; it leaves both out for the default `"auto"`. Deploys from a git push apply the file once the server supports it.

`rumpty init` writes a starter file, `rumpty config validate` checks one offline, and `rumpty config pull` writes one from a deployment's current settings.

## Go package

Go programs can read the file with [`pkg/rumptytoml`](../pkg/rumptytoml): `rumptytoml.Load(dir)` reads `dir/rumpty.toml` (returning `rumptytoml.ErrNotFound` when there is none), and `rumptytoml.Parse(data)` parses bytes. A `nil` field means the file doesn't set it.
