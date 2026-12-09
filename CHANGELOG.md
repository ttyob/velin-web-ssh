# 更新日志与发布说明

本文档记录 Jeex Terminal 各版本的主要功能演进、修复内容与升级提示。完整安装包与校验文件请前往 [GitHub Releases](https://github.com/ttyob/velin-web-ssh/releases)。

## v0.3.83

### 新增功能

- **服务端 AI 任务中心与离线提醒**
  - 新增 `aiTaskCenter` 服务端状态追踪，客户端断线或锁屏期间持续探测 Claude Code / Codex / Antigravity CLI 的执行中、待确认与完成状态，并按账号隔离推送任务快照与增量变更。
  - 轮询按状态分档（执行中/待确认 2s、空闲 15s、其余 30s），状态需稳定 1.2s 才提交，单次抓屏失败不会产生假通知。
  - 集成 Telegram AI 任务通知（可独立开关），仅在需要人工介入或任务完成/中断且最近 45 秒无活跃查看时推送，消息附带一键回到对应会话的链接。
- **Android 客户端能力增强**
  - 新增后台 AI 任务监控服务（`AiTaskMonitorService`）：常驻通知维持任务连接，锁屏或切后台也能收到等待确认 / 完成 / 中断提醒，带「打开会话」「静音本次」动作，后台 30 分钟无任务活动自动停止。
  - AI 输入框新增语音输入，识别结果追加到草稿；新增 AI 消息代码块语法高亮与 Markdown 链接 / 文件引用处理。
  - 新增多服务器管理与切换（独立保存登录状态）、账户与安全设置弹窗。
  - 代码编辑器接入 Sora Editor（TextMate 语法高亮），新增远端文件预览与分享弹窗。
  - 新增主机实时资源监控面板（CPU / 内存 / 磁盘 / 进程）。
  - 终端新增输出搜索、单击打开屏幕链接、双指缩放提交字号 / 虚拟宽度。
- **构建与协作规范**
  - 新增根目录 `Makefile` 统一构建与测试入口（`make server` / `web` / `android` / `android-release` / `fnos` / `test`），统一产物输出至 `dist/`。

### 优化与修复

- agy 额度失败（Individual quota reached）会作为本轮错误提示，不再一直停在执行中。
- AI 对话增量推送与终端状态读取统一走新的 `session_ai_terminal_state` 判定，减少重复抓屏。
- 关闭会话的 Web 脚本与工作区视图同步更新，修复关闭后的状态残留。

### 下载与升级说明

- **Docker**：`ghcr.io/ttyob/velin-web-ssh:v0.3.83`（`linux/amd64` / `linux/arm64`），也可在「设置 → 版本更新」一键升级。
- **飞牛 fnOS**：下载对应架构的 `.fpk` 安装包并通过应用中心升级。
- **Windows x64**：下载 `velin-web-ssh-windows-gui-amd64-v0.3.83.exe`，支持窗口 / 服务双模式与应用内更新。
- **Android**：下载 `jeex-terminal-0.3.83-release.apk` 安装；使用正式证书签名（`CN=Jeex Terminal`），若此前安装过调试签名版本请先卸载后再安装。后续版本可直接在「设置 → 检查更新」升级。

---

## v0.3.82

### 重点新功能

- **AI CLI 实时对话与托管**
  - 支持将远端 SSH / tmux 会话中的 **Claude Code**、**Codex** 与 **Antigravity CLI（agy）** 绑定为实时 AI 对话，也支持在向导中选定主机与项目目录一键启动新会话。
  - 新增实时对话流与逐字呈现效果，支持 Markdown 渲染（标题、代码块、列表、任务列表、引用与链接）。
  - 自动拆分回复中的 `<think>` / `<thinking>` / `<thought>` 推理片段，并将工具调用与思考过程折叠展示在消息流中。
  - 支持实时展示当前会话的 Token 用量与费用估算（input / cached / cacheWrite / output / reasoning / total），并支持在面板中切换模型。
  - 支持统一识别并回传 Claude / Codex / agy 的终端确认与审批提示，保留单次 `requestID` 与画面指纹校验。
  - 兼容新版 Codex SQLite 会话数据库（只读 `mode=ro` 查询定位会话记录），并支持点击 AI 对话顶部的项目目录直接打开对应 SFTP 文件夹。

- **原生 Android 客户端（`mobile2`）**
  - 全新 Kotlin + Jetpack Compose 原生客户端，包名 `app.jeex.terminal`，支持 Android 8.0+。
  - 完整覆盖 SSH 原生终端（修复 CJK 字符宽度与输入法兼容、支持 tmux 滚动与鼠标状态同步）、会话管理、AI CLI 实时对话、SFTP 文件管理与编辑、内网 Web 代理浏览器。
  - 支持生物识别 / PIN 应用锁、自动重连与优化后的历史回放上限。
  - 内置 GitHub Release 应用内检查更新（自动下载并校验 APK 完整性）。

### 优化与修复

- 修复 Android 终端中 CJK 宽字符排版异常与输入法组合输入问题。
- 修复移动端文件下载偶发保存空文件的问题。
- 优化移动端性能、断线重连策略、AI 对话顶栏动态收起与增量消息合并逻辑。
- 修复 Codex 模型目录过滤掉带斜杠（`/`）slug 导致部分型号不可见的问题。
- 终端转发 tmux 鼠标状态到客户端，改善移动端与桌面端滚动体验。

### 下载与升级说明

- **Docker**：`ghcr.io/ttyob/velin-web-ssh:v0.3.82`（`linux/amd64` / `linux/arm64`），也可在「设置 → 版本更新」一键升级。
- **飞牛 fnOS**：下载对应架构的 `.fpk` 安装包并通过应用中心升级。
- **Windows x64**：下载 `velin-web-ssh-windows-gui-amd64-v0.3.82.exe`，支持窗口 / 服务双模式与应用内更新。
- **Android**：下载 `jeex-terminal-0.3.82-release.apk` 安装；使用正式证书签名（`CN=Jeex Terminal`），若此前安装过调试签名版本请先卸载后再安装。后续版本可直接在「设置 → 检查更新」升级。
