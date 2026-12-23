# Codex Health · Linux x86_64

Unofficial fork of openai/codex rust-v0.180.0 (cc8ab2ea5654c15673ca3095fee461c88429a0c3). Independent from feat/auth-reload.

## 安装和更新

首次 Release 成功后，重复使用同一命令。需要 Bash、curl、GNU coreutils 和 tar。

```bash
curl -fsSL https://raw.githubusercontent.com/nickrunning/codex/mod/health-0.180.0/health-mod/install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
hash -r
type -a codex
```

默认安装到 ~/.local/bin/codex，设置 CODEX_BIN_DIR 可改目录。可将 PATH 设置写进自己的 shell 启动文件。安装器从本仓库选择最近 100 个发布中的最高 health 版本，也可导出 CODEX_HEALTH_TAG 指定标签。SHA256 校验、解包和版本检查成功后才切换链接。校验用于检测损坏，信任来源仍是本仓库。沿用现有 Codex 配置。更新请用上述命令，官方更新器不提供此分支。

若目标原先存在，用 mv -Tf ~/.local/bin/codex.previous ~/.local/bin/codex 回退一步。若官方命令在其他目录，移走安装器创建的链接即可恢复。旧包保留在 XDG_DATA_HOME 或 ~/.local/share 下的 codex-health 目录。

## 状态栏

在 /statusline 里勾选 model-health-10 或 model-health-20 并保存。也可在已有 [tui] 的 status_line 列表追加其中一个字符串。第一次渲染后开始采集。最新在右，● 表示至少有一个 buffering 响应头，× 表示可观察的头集合里两个都缺失，? 表示无可用响应头。比例为双缺失数除以已知样本数。只统计已完成响应，未知占窗口位置但不计入分母。

仅在本地进程内存保留最近 20 项，进程内多个会话和子任务共享，关闭显示后进程退出时清空。独立远程 app-server 不共享历史。SSE 使用 HTTP 响应头，WebSocket 只使用本次 codex.response.metadata。无额外网络探测，不存原始头，不改变请求和安全处理。此信号不能证明实际模型或风控状态。

## 发布

向 mod/health-0.180.0 推送会构建 musl x64，测试并发布 health-v0.180.0-r<run_number>，不修改仓库默认分支或 Latest 指向。构建需要允许 GitHub Actions，发布作业需要 contents:write。二进制保留上游版本号，Mod 修订号见安装路径。
