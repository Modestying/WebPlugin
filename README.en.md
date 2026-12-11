# WebPlugin

[中文](README.md)

A Vue 3 and Go plugin platform. The host serves an extension center and hot-loads packages from `plugin/`. Each package contains a frontend page and its own Go backend. Adding, replacing, or deleting a ZIP updates the browser without restarting the host or refreshing the page manually.

## Layout

| Path | Contents |
| --- | --- |
| [cmd/host](cmd/host) | Host process: pages, plugin routes, and the configuration API |
| [cmd/pack](cmd/pack) | Packs a frontend directory and backend executable into `<id>.zip` |
| [internal/plugins](internal/plugins) | ZIP validation, process lifecycle, and versioned routes |
| [internal/pluginconfig](internal/pluginconfig) | SQLite storage for configuration, keyed by plugin ID |
| [internal/web](internal/web) | Static files, catalog SSE, and the plugin reverse proxy |
| [web](web) | Vue 3 + TypeScript extension center |
| [examples](examples) | Example plugins that can be built independently |
| [plugin](plugin) | Runtime directory for ZIP packages; the repository keeps it empty |

## Requirements

Building requires Go 1.24+, Node.js 22.12+, and npm. The host can be deployed on Linux or macOS. The default target is the build machine. Set `TARGET_OS` and `TARGET_ARCH` for cross-compilation:

```sh
make build TARGET_OS=linux TARGET_ARCH=amd64
```

A deployment machine only needs `dist/webplugin`, `web/dist/`, and a plugin directory. It does not need Go or Node.js.

## Build and run

```sh
make build
./dist/webplugin --addr 127.0.0.1:8080 --web-dir web/dist --plugin-dir plugin
```

Open <http://127.0.0.1:8080/>. Common flags:

| Flag | Default | Purpose |
| --- | --- | --- |
| `--addr` | `127.0.0.1:8080` | HTTP listen address |
| `--web-dir` | `web/dist` | Built extension center |
| `--plugin-dir` | `plugin` | Directory containing plugin ZIPs |
| `--config-db` | `data/plugin-config.db` | Plugin configuration database |
| `--scan-interval` | `500ms` | Directory scan interval |

The host starts each plugin on the same machine. Extraction uses the system temporary directory, which must allow file execution. Set `TMPDIR` to choose another location.

## Install, update, and remove

Build an example, then place the ZIP in `plugin/` atomically:

```sh
make example
cp dist/hello.zip plugin/.hello.tmp && mv -f plugin/.hello.tmp plugin/hello.zip
```

The extension center shows "Hello 示例". To update, rebuild and replace the original file the same way:

```sh
make example VERSION=2.0.0
cp dist/hello.zip plugin/.hello.tmp && mv -f plugin/.hello.tmp plugin/hello.zip
```

The temporary file must be in the same directory as the destination so `mv` is atomic. `cmd/pack -out plugin/hello.zip` can also write the package directly. The host switches the page and API only after the new backend passes its health check. Existing requests have up to 3 seconds to drain. A corrupt package or a failed startup is logged, and the running version stays active. After a host restart, packages are loaded again from the ZIPs in the directory, so roll back by installing the previous working ZIP.

Deleting `plugin/hello.zip` uninstalls the plugin. Its menu entry and routes disappear, and its backend exits after requests drain.

## Example plugins

| Command | Plugin | Description |
| --- | --- | --- |
| `make example` | Hello | Page calls the Go API shipped in the package |
| `make calculator` | Calculator | Arithmetic, parentheses, negative numbers, and decimals, with up to 12 decimal places |
| `make database` | Database demo | Enter a MySQL connection and table name, then preview 10 rows |
| `make crud` | CRUD demo | Uses the connection compiled into the program to manage `notes` |
| `make settings` | WeChat and GitHub settings | Save an address and secret, or a username and password |

Install the other examples the same way:

```sh
make calculator
cp dist/calculator.zip plugin/.calculator.tmp && mv -f plugin/.calculator.tmp plugin/calculator.zip
```

The database demo resolves the host on the **machine running the Go host**. `127.0.0.1` means that machine, not the browser. It runs `SELECT * FROM <table> LIMIT 10`, does not accept custom SQL, and does not guarantee row order. TLS with certificate verification is enabled by default. Clear TLS in the page when connecting to a local MySQL server that has no trusted certificate. This plugin does not store credentials, and the account only needs `SELECT` on the target table.

The CRUD demo reads its connection from [examples/crud-plugin/dbconfig.json](examples/crud-plugin/dbconfig.json) and embeds that file with Go `embed`. The sample points to database `crud_demo` at `127.0.0.1:3306`, with user `crud_demo`, password `crud-demo`, and TLS disabled. Create that database first and grant the account permission to create and modify the `notes` table. On first use the plugin runs `CREATE TABLE IF NOT EXISTS notes`. The list returns the latest 50 rows. After editing `dbconfig.json`, run `make crud` again and replace the ZIP. A 502 response containing "无法连接 dbconfig.json 中的数据库" means MySQL is not reachable at that address, or the account and database do not match the file.

## Plugin configuration

The host stores configuration in SQLite, keyed by plugin ID. Deleting a ZIP or restarting the host does not delete those rows. Reinstalling the plugin displays the saved values again.

```sh
make settings
cp dist/wechat.zip plugin/.wechat.tmp && mv -f plugin/.wechat.tmp plugin/wechat.zip
cp dist/github.zip plugin/.github.tmp && mv -f plugin/.github.tmp plugin/github.zip
```

The WeChat plugin saves a server address and secret. The GitHub plugin saves a username and password. Values are stored in plaintext in `data/plugin-config.db`, and the file is readable and writable only by its owner. While a plugin is installed, a same-origin page can read its configuration.

## Develop a plugin

Start from the [example backend](examples/hello-plugin/main.go) and [example page](examples/hello-plugin/ui/index.html). Run `go run ./cmd/pack -h` for packaging options. The ZIP must be named `<id>.zip` and contain `manifest.json` at its root:

```json
{
  "schemaVersion": 1,
  "id": "hello",
  "name": "Hello 示例",
  "version": "1.0.0",
  "ui": "ui/index.html",
  "backend": "bin/backend",
  "os": "linux",
  "arch": "amd64",
  "config": [
    {"key": "address", "label": "服务器地址", "type": "url", "required": true},
    {"key": "secret", "label": "密钥", "type": "secret", "required": true}
  ]
}
```

- `id` contains lowercase letters, digits, and hyphens, and starts with a letter or digit. The backend `os` and `arch` must match the deployment machine. A ZIP is limited to 128 MiB, 256 MiB uncompressed, and 4,096 entries.
- `config` is optional and allows at most 16 fields. `type` is `text`, `secret`, or `url`. Pass the field list with `cmd/pack -config fields.json`.
- Put the frontend under `ui/`. Reference assets with relative paths (`base: './'` in Vite), and prefer hash routing. Pages and APIs share `/plugins/<id>/<revision>/`. From `ui/index.html`, call `/hello` with `fetch('../api/hello')`.
- The backend is a separate HTTP program. The host supplies `PLUGIN_ID`, `PLUGIN_VERSION`, `PLUGIN_ROOT`, `PLUGIN_ADDR`, and `PLUGIN_READY_FILE`. Listen on `PLUGIN_ADDR` (`127.0.0.1:0`), atomically write the actual address to `PLUGIN_READY_FILE`, and make `GET /healthz` return 200 with `X-Plugin-Id: <id>`. The health check allows 5 seconds. The host forwards `/plugins/<id>/<revision>/api/hello` to the plugin's `/hello`, preserving the method, query, and body. The plugin should exit on `SIGTERM`.
- An installed plugin that declares `config` uses `GET /api/plugins/<id>/config` and `PUT /api/plugins/<id>/config`. The body may contain only the string fields declared in the manifest. Those routes are unavailable while the plugin is uninstalled, but the database row remains.
- `GET /api/plugins` returns the current catalog. The extension center subscribes to `GET /api/plugins/events` and receives a full snapshot on connect and on every change. A reverse proxy in front of the host must disable response buffering for SSE and allow long-lived connections.

Install only trusted extensions. A backend runs as the host's operating-system account, and its page is a same-origin iframe. Neither the separate process nor the iframe is a security sandbox. The host listens only on the local machine by default. Put HTTPS and access control in front of it before exposing it remotely.

## Files excluded from Git

[.gitignore](.gitignore) excludes:

- `dist/`, `web/dist/`, and `web/node_modules/`: build output and frontend dependencies.
- `plugin/*.zip`: extension packages installed at runtime. `plugin/.gitkeep` keeps the directory.
- `data/` and every `*.db`: the host configuration database, which may contain secrets, usernames, and passwords.
- SQLite temporary files, Go test output, `.DS_Store`, and editor swap files.

[examples/crud-plugin/dbconfig.json](examples/crud-plugin/dbconfig.json) is example source and is committed. Change its account and password before connecting to a real database. Do not commit production credentials, and do not distribute a plugin binary that contains them.

## Verification

```sh
make test
go test -race ./...
```

`make test` runs `go test ./...` and the frontend type check. The integration test uses a real plugin subprocess to cover hot installation, rejection of a corrupt package, keeping the old version after startup failure, synchronized page and API switching, request draining, SSE reconnection, and removal.
