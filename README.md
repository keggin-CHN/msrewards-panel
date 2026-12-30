# Microsoft Rewards 本地控制台

**[简体中文](README.md) | [English](README.en.md)**

轻量级、零第三方依赖的 Windows 本地控制面板（Go + 原生 HTML/CSS/SVG），内嵌桌面悬浮窗与系统托盘图标，用于管理本地运行的 `msrewards_ql.js` Microsoft Rewards 任务脚本。

## 功能特性

- **极简本地控制台**（默认 `http://127.0.0.1:18920`，仅监听回环地址，零外部 CDN，前端资源通过 `embed.FS` 内嵌）
- **运行总览**：当前积分余额、今日/昨日变化、连续打卡天数、SVG 趋势折线图与 10 张可交互任务卡片（含「在必应上浏览」`ExploreOnBing`）
- **任务详情抽屉**：展示来自真实日志的失败根因分析、时间线关联记录与任务开关快捷操作
- **日志与归档**：支持按日期/级别/关键词筛选的历史运行记录，以及基于 SSE 的实时日志流
- **策略与计划任务**：可开关 `MSR_TASK_*` 任务与节奏/安全策略，并调整 Windows 计划任务执行间隔（`15 / 30 / 45 / 60 / 120` 分钟）
- **凭据与 CDP 浏览器**：凭据脱敏健康检查、只写更新、内存态 `.har` 拖拽一键导入 `MSR_COOKIE`（兼容 HTTP/2 多条 Cookie 头合并），以及自定义 Chromium/Edge CDP 路径与端口设置
- **网络诊断**：5 路出口地区探测及 IPv4 / IPv6 延迟对比
- **桌面悬浮窗与系统托盘**：置顶可拖动的 Win32 迷你悬浮徽章，实时显示当前积分，单击打开控制台；右键「全部退出」会同步停止当前任务、暂停计划任务并优雅关闭独立 CDP 浏览器（下次打开面板时自动恢复计划任务）

## 下载与使用

1. 前往 [Releases](../../releases) 页面下载 `msrewards-panel.exe`（以及可选的 `SHA256SUMS.txt`）。
2. 将 `msrewards-panel.exe` 放入 `<你的 msrewards 目录>\panel\`（其中 `<你的 msrewards 目录>` 包含 `msrewards_ql.js` 与 `.env.local`）。
3. 校验文件哈希：
   ```powershell
   Get-FileHash .\msrewards-panel.exe -Algorithm SHA256
   ```
4. 启动程序：
   ```powershell
   .\msrewards-panel.exe --open
   ```

## 从源码构建

需要 Windows 环境下的 Go 1.26+（`windows/amd64`，零第三方 Go 模块依赖）：

```powershell
# 可选：嵌入 Windows 应用图标资源
go install github.com/akavel/rsrc@latest
rsrc -ico msrewards-panel.ico -o rsrc_windows_amd64.syso

# 编译单文件 GUI 可执行程序（无命令行黑框，剔除本地构建路径）
go vet ./...
go build -trimpath -ldflags="-H=windowsgui -s -w" -o msrewards-panel.exe .
```

### 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--addr` | `127.0.0.1:18920` | 监听地址（仅允许回环地址 `127.0.0.1` / `localhost`） |
| `--dir` | `panel\` 的上级目录（找不到时回退为 `D:\msrewards`） | 存放 `msrewards_ql.js` 与 `.env.local` 的目录 |
| `--open` | `false` | 启动时在默认浏览器中打开控制台（已运行时直接唤起页面） |
| `--no-widget` | `false` | 无头模式运行，不创建 Win32 悬浮窗与系统托盘图标 |

## 安全说明

- 仅绑定 `127.0.0.1` / `localhost`，并启用 `Host` / `Origin` 校验以及每次会话独立的 `X-Panel-Token` CSRF 保护。
- 界面、API 响应与 SSE 日志流中均不会回显原始 `MSR_REFRESH_TOKEN` 或 `MSR_COOKIE` 值。
- 对 `.env.local`、`panel-config.json`、`widget-pos.json` 与 `.ms_rewards_state.json` 的所有写入均采用原子替换（先写临时文件再重命名）。

## 许可证

本项目基于 [MIT License](LICENSE) 开源。

## 免责声明

自动化操作 Microsoft Rewards 可能违反 Microsoft Rewards 服务条款，并可能导致账号受限或积分作废。请自行评估并承担使用风险。
