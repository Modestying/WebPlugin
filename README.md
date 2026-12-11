# WebPlugin

[English](README.en.md)

Vue 3 + Go 插件平台。宿主提供扩展中心，并在 `plugin/` 中热加载扩展包。每个扩展包同时包含前端页面和独立的 Go 后端；放入、替换或删除 ZIP 后，浏览器会自动更新，无需重启宿主或手动刷新。

## 目录

| 路径 | 内容 |
| --- | --- |
| [cmd/host](cmd/host) | 宿主程序，提供页面、插件路由和配置接口 |
| [cmd/pack](cmd/pack) | 把前端目录和后端程序打成 `<id>.zip` |
| [internal/plugins](internal/plugins) | ZIP 校验、进程生命周期和版本化路由 |
| [internal/pluginconfig](internal/pluginconfig) | 用 SQLite 按插件 ID 保存配置 |
| [internal/web](internal/web) | 静态页面、清单 SSE 和插件反向代理 |
| [web](web) | Vue 3 + TypeScript 扩展中心 |
| [examples](examples) | 可独立构建的示例插件 |
| [plugin](plugin) | 运行时放置 ZIP 的目录，仓库只保留空目录 |

## 环境

构建需要 Go 1.24+、Node.js 22.12+ 和 npm。宿主可部署到 Linux 或 macOS。默认目标平台是构建机；交叉构建时设置 `TARGET_OS` 和 `TARGET_ARCH`：

```sh
make build TARGET_OS=linux TARGET_ARCH=amd64
```

部署机只需要 `dist/webplugin`、`web/dist/` 和一个插件目录，不需要安装 Go 或 Node.js。

## 构建并运行

```sh
make build
./dist/webplugin --addr 127.0.0.1:8080 --web-dir web/dist --plugin-dir plugin
```

打开 <http://127.0.0.1:8080/>。常用参数：

| 参数 | 默认值 | 作用 |
| --- | --- | --- |
| `--addr` | `127.0.0.1:8080` | HTTP 监听地址 |
| `--web-dir` | `web/dist` | 扩展中心的构建目录 |
| `--plugin-dir` | `plugin` | 插件 ZIP 目录 |
| `--config-db` | `data/plugin-config.db` | 插件配置数据库 |
| `--scan-interval` | `500ms` | 目录扫描间隔 |

插件由宿主在本机启动。解压使用系统临时目录，该目录必须允许执行文件；需要时用 `TMPDIR` 指定位置。

## 安装、更新和卸载

先构建示例，再把 ZIP 原子投放到 `plugin/`：

```sh
make example
cp dist/hello.zip plugin/.hello.tmp && mv -f plugin/.hello.tmp plugin/hello.zip
```

扩展中心会出现「Hello 示例」。更新时重新构建并用同样方式替换原文件：

```sh
make example VERSION=2.0.0
cp dist/hello.zip plugin/.hello.tmp && mv -f plugin/.hello.tmp plugin/hello.zip
```

临时文件必须与目标 ZIP 位于同一目录，`mv` 才能原子替换。也可以让 `cmd/pack -out plugin/hello.zip` 直接写入目标位置。新版后端通过健康检查后，宿主才切换页面和 API；旧请求最多排空 3 秒。坏包或启动失败会记入日志，并继续运行当前版本。宿主重启后从目录中的 ZIP 重新加载，因此回退时要重新投放上一份可用 ZIP。

删除 `plugin/hello.zip` 即卸载。菜单和路由会移除，后端在请求排空后退出。

## 示例插件

| 命令 | 插件 | 说明 |
| --- | --- | --- |
| `make example` | Hello 示例 | 页面调用包内 Go API |
| `make calculator` | 计算器 | 四则运算、括号、负数和小数，结果最多 12 位小数 |
| `make database` | 数据库 Demo | 页面填写 MySQL 连接和表名，查询前 10 条 |
| `make crud` | CRUD Demo | 使用编译进程序的连接，对 `notes` 做增删改查 |
| `make settings` | 微信配置、GitHub 配置 | 分别保存地址/密钥和账号/密码 |

投放方式和 Hello 示例相同，例如：

```sh
make calculator
cp dist/calculator.zip plugin/.calculator.tmp && mv -f plugin/.calculator.tmp plugin/calculator.zip
```

数据库 Demo 的主机由 **Go 宿主所在机器** 解析。`127.0.0.1` 指宿主，不是浏览器。它执行 `SELECT * FROM <表名> LIMIT 10`，不接受自定义 SQL，也不保证返回顺序。默认启用 TLS 并校验证书；连接未配置受信任证书的本机 MySQL 时，可在页面取消 TLS。该插件不保存凭据，账号只需目标表的 `SELECT` 权限。

CRUD Demo 的连接写在 [examples/crud-plugin/dbconfig.json](examples/crud-plugin/dbconfig.json)，构建时用 Go `embed` 编进后端。示例值是 `127.0.0.1:3306` 的 `crud_demo` 库，账号 `crud_demo`，密码 `crud-demo`，TLS 关闭。使用前先创建该库，并授予账号创建和修改 `notes` 表的权限。插件首次访问时执行 `CREATE TABLE IF NOT EXISTS notes`，列表返回最近 50 条。修改 `dbconfig.json` 后必须重新执行 `make crud` 并替换 ZIP。新增记录返回 502 且错误为「无法连接 dbconfig.json 中的数据库」时，说明这个地址上没有可连接的 MySQL，或账号、库名与文件不一致。

## 插件配置

宿主把配置按插件 ID 存在 SQLite 中。删除 ZIP 或重启宿主都不会删除记录；插件重新安装后，页面会读回原内容。

```sh
make settings
cp dist/wechat.zip plugin/.wechat.tmp && mv -f plugin/.wechat.tmp plugin/wechat.zip
cp dist/github.zip plugin/.github.tmp && mv -f plugin/.github.tmp plugin/github.zip
```

「微信配置」保存服务器地址和密钥，「GitHub 配置」保存账号和密码。这些值以明文写入 `data/plugin-config.db`，文件权限仅所有者可读写。插件处于安装状态时，同源页面可以读取它的配置。

## 开发插件

参考 [示例后端](examples/hello-plugin/main.go) 和 [示例页面](examples/hello-plugin/ui/index.html)。`go run ./cmd/pack -h` 可查看打包参数。ZIP 文件名必须是 `<id>.zip`，根目录包含 `manifest.json`：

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

- `id` 使用小写字母、数字和短横线，并以字母或数字开头。后端的 `os` 和 `arch` 必须匹配部署机。ZIP 不超过 128 MiB，解压后不超过 256 MiB，条目不超过 4096 个。
- `config` 可选，最多 16 项。`type` 为 `text`、`secret` 或 `url`。打包时使用 `cmd/pack -config fields.json`。
- 前端放在 `ui/`。资源使用相对路径（Vite 设置 `base: './'`）；前端路由建议使用 hash 模式。页面与 API 共用 `/plugins/<id>/<revision>/`。从 `ui/index.html` 调用 `/hello` 时使用 `fetch('../api/hello')`。
- 后端是独立 HTTP 程序。宿主传入 `PLUGIN_ID`、`PLUGIN_VERSION`、`PLUGIN_ROOT`、`PLUGIN_ADDR` 和 `PLUGIN_READY_FILE`。程序监听 `PLUGIN_ADDR`（值为 `127.0.0.1:0`），把实际地址原子写入 `PLUGIN_READY_FILE`，并让 `GET /healthz` 返回 200 和 `X-Plugin-Id: <id>`。健康检查时限为 5 秒。宿主把 `/plugins/<id>/<revision>/api/hello` 转发为插件的 `/hello`，保留方法、查询参数和正文。插件应响应 `SIGTERM` 并退出。
- 已安装且声明了 `config` 的插件使用 `GET /api/plugins/<id>/config` 和 `PUT /api/plugins/<id>/config`。请求体只能包含清单声明的字符串字段。插件未安装时这两个地址不可用，数据库记录仍保留。
- `GET /api/plugins` 返回当前清单。扩展中心订阅 `GET /api/plugins/events`，连接时和每次变化都收到完整快照。前面有反向代理时，需要为 SSE 关闭响应缓冲并允许长连接。

只安装可信扩展。后端以宿主的系统账号运行，页面使用同源 iframe；独立进程和 iframe 都不是安全沙箱。宿主默认只监听本机。需要远程访问时，在宿主前配置 HTTPS 和访问控制。

## 不进入版本库的文件

[.gitignore](.gitignore) 排除以下内容：

- `dist/`、`web/dist/` 和 `web/node_modules/`：构建结果与前端依赖。
- `plugin/*.zip`：运行时安装的扩展包。目录本身通过 `plugin/.gitkeep` 保留。
- `data/` 和所有 `*.db`：宿主配置库，可能包含密钥、账号和密码。
- SQLite 临时文件、Go 测试产物、`.DS_Store` 和编辑器交换文件。

[examples/crud-plugin/dbconfig.json](examples/crud-plugin/dbconfig.json) 是示例源码，会被提交。接入真实数据库前请修改其中的账号和密码；不要把生产凭据提交到仓库，也不要把含生产凭据的插件二进制发布出去。

## 验证

```sh
make test
go test -race ./...
```

`make test` 运行 `go test ./...` 和前端类型检查。集成测试使用真实插件子进程覆盖热安装、坏包与启动失败回退、页面和 API 同步切换、请求排空、SSE 重连以及卸载。
