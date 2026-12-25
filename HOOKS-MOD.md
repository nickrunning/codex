# Codex Response Hooks + codex-health

Linux x86_64 非官方构建，基于 openai/codex rust-v0.180.0。此分支保留上游 TUI。Rust 只扩展 PostModelRequest；Go 程序独立处理存储、规则和 MCP 状态栏。两者分别发布，原有 Health r2 与 auth-reload 分支不受影响。

## 安装与更新

需要 Bash、curl、GNU coreutils、tar。安装器使用公开 GitHub Releases API，按版本选取最近 100 个发布里的 hooks-v 和 monitor-v，校验两个 SHA256，已有核心包则复用。可用 CODEX_HOOKS_TAG 和 CODEX_MONITOR_TAG 固定版本。校验用于发现传输损坏，信任根仍是本仓库。

```bash
curl -fsSL https://raw.githubusercontent.com/nickrunning/codex/mod/response-hooks/health-mod/install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
hash -r
type -a codex
codex
```

### 版本查询返回 403

GitHub Releases API 请求失败时，安装器会提示并使用内置的已发布版本清单，可能落后于最新版本。可同时指定两个完整标签，跳过 API 查询。

```bash
curl -fsSL https://raw.githubusercontent.com/nickrunning/codex/mod/response-hooks/health-mod/install.sh | CODEX_MONITOR_TAG=monitor-v1.1.0-r5 bash -s -- hooks-v0.177.4-r2
```

若脚本本身或 Release 附件返回 403，固定版本无法解决该下载错误。附件下载失败会打印网址并停止，不切换现有命令。

### 指定核心版本

不带参数时选择版本号最高的 Mod 核心。以下命令选择 0.177.4 的最新修订，找不到时停止安装。每次更新或切换时都要指定目标版本。监测程序仍默认使用最新版。

```bash
curl -fsSL https://raw.githubusercontent.com/nickrunning/codex/mod/response-hooks/health-mod/install.sh | bash -s -- 0.177.4
```

也接受 `--version 0.177.4` 或完整标签（例如 `hooks-v0.180.0-r1`），命令行参数优先于 CODEX_HOOKS_TAG。切回 0.180.0 时把末尾的版本号改成 0.180.0。按版本号查找只覆盖最近 100 个 Release，完整标签可直接下载。各版本独立存放，共用命令入口、配置和历史。

### 同步后台服务

首次安装会固定当前 Mod 的 Daemon。再次安装时会比较实际二进制文件，已固定且内容一致就跳过。需要替换已有 Daemon 时，Codex 会请求确认。若有任务正在执行或排队，选 `n` 暂缓重启。无交互终端时也会暂缓替换。

暂缓期间可用 `codex --no-daemon` 启动独立会话。任务结束后执行 `codex app-server daemon update --from-cli` 完成同步。后台服务运行时，可用 `codex app-server daemon version` 查看 CLI 和服务版本。

首次启动时，在启动提示或 /hooks 里审核新加的 codex-health collect 命令。安装器不会替你信任 Hook。默认只注册 Hook。安装和更新均保留现有状态栏配置及 MCP 注册。使用内联 TOML Hook 时，只追加缺少的 Hook 配置。旧版若已启用 MCP，升级后仍会保留。

## 可选 MCP

执行 `codex-health mcp enable` 只注册服务。重启 Codex 后，可自行在 `/statusline` 选择 codex-health / statusline 接管整行。要停用，先在 `/statusline` 切换到其他 Provider 或原生状态栏，再执行 `codex-health mcp disable`。只使用命令行统计时无需启用 MCP。

默认命令安装到 ~/.local/bin，可设置 CODEX_BIN_DIR。已有同名文件会备份一份为 .previous。包装脚本默认启用 CODEX_RESPONSE_METADATA=1。裸二进制默认关闭，使用 `CODEX_RESPONSE_METADATA=0 codex --no-daemon` 可在独立会话里关闭额外字段。已运行的 Daemon 沿用启动时的环境。不要用官方升级器覆盖 Mod。长期使用需把安装目录放在 PATH 前面。

## 查看统计

```bash
codex-health status
codex-health history
codex-health history THREAD_ID MODEL_ID
codex-health watch
codex-health watch THREAD_ID
codex-health watch THREAD_ID MODEL_ID
```

watch 每秒读取一次本地数据库，启动时显示快照，随后只在结果或最新请求变化时追加一行。可重定向到文件，按 Ctrl+C 退出。没有样本时会等待。轮询间隔内的多条请求会汇总到一次刷新中。同一线程和模型连续 3 次缺少整份响应元数据时，watch 会提示一次。仅缺响应头不会触发提示。

无参数选择最近线程和模型。仅保存已完成的 sampling，压缩、失败和取消不计入。按 thread_id + request_id 去重，重试保留更高 attempt_number。按线程和请求模型分组，子线程独立。SQLite 最多保留 10000 条，位于 $CODEX_HOME/codex-health/history.db，CODEX_HOME 默认 ~/.codex。历史顺序为本地回调写入次序。不要在多个账号之间复用同一个 CODEX_HOME。

● 至少一个指定头存在，× 两个头都缺失，? 没有可用的头集合。最新在右，百分比是 × / 已知样本数。该指标不证明模型降级，top_p 也不是模型标识。WebSocket 只看当前响应，握手头不复用。

在 $CODEX_HOME/codex-health/settings.json 写入以下示例。每次状态栏读取时生效。window 支持 1 到 100；rule 可改为 either-missing，任一头缺失就标 ×。

```json
{"window":20,"rule":"both-missing","show_top_p":true,"show_server":true}
```

## 自定义外部回调

按上游标准方式在 hooks.json 注册其他命令，命令从 stdin 读一份 PostModelRequest JSON。如果已有 TOML 事件配置，在同一 TOML 中追加，不要混用两个来源。安装器默认合并 hooks.json，检测到现有 TOML 事件时追加到 TOML。遇到无法安全合并的格式会中止。

```json
{"hooks":{"PostModelRequest":[{"hooks":[{"type":"command","command":"/absolute/path/to/observer","async":true}]}]}}
```

启用后，所有已信任的 PostModelRequest 处理器都能读取额外的 response_metadata。示意如下。

```json
{"version":1,"transport":"websocket","headers_available":true,"headers":{"x-codex-safety-buffering-enabled":"true"},"server_model":"example","top_p":0.95,"temperature":null,"stream_ms":1210}
```

只允许导出 x-codex-safety-buffering-enabled 和 x-codex-safety-buffering-faster-model。stream_ms 为读取流的时间，非完整请求时延。服务端可不返回模型或采样参数。原始头内容不会写入本工具的 SQLite，数据库保存存在性标记。上游 Hook 自带工作目录、转录文件路径等信息，务必审核外部处理器。

## 卸载和开发

若启用了 MCP，先按上文停用。要恢复官方 Daemon 更新，请在任务结束后执行 `codex app-server daemon update`（不加 `--from-cli`）。执行 codex-health uninstall 只注销 Hook。备份保存在 $CODEX_HOME/codex-health/backup-*，历史不删除。如果手动切过 Provider，请在 /statusline 选 Default。将安装目录下的 codex.previous 恢复为 codex，或者仅移除安装器创建的包装脚本以使用 PATH 里的原版。确认后再移除 codex-health。

外部工具从 health-mod 目录运行 go test -race ./... 和 CGO_ENABLED=0 go build -o codex-health .。修改 health-mod 触发 monitor 系列发布，修改 codex-rs 触发 hooks 系列发布。推送到 mod/response-hooks 自动执行，两个流程都不改变 Latest。更新检测规则无需重新编译 Rust。
