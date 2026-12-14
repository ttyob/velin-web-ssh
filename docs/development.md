# 开发与构建

[返回首页](../README.md)

Android 客户端位于 `mobile2/`（原生 Kotlin / Jetpack Compose）：[需求与规格](../mobile2/REQUIREMENTS.md)。

需要 Go 1.27.3、Node.js 18.20.4 或更高版本，以及 npm。

## 临时数据

联调、复现、构建和真机验收产生的临时数据一律保存在项目目录内，不得写入 `/tmp`、`/var/tmp` 或项目外的其他路径。数据库副本、测试实例数据、日志、截图、录屏、安装包和导出文件统一放在 `artifacts/tmp/<任务名>/`；`artifacts/` 已被 `.gitignore` 忽略，不会进入提交。任务结束后可按需清理，但清理前必须确认不再有进程使用这些文件。

## Git 提交与连接错误

“提交”仅创建本地提交；“提交并推送”依次执行 commit 和普通 push，不以前置 fetch 阻断提交，远端领先时由 Git 的 non-fast-forward 检查拒绝推送。只有“提交并同步”保留远程检查和 pull；已创建提交后的推送失败必须提示无需重复提交。分支落后不禁用本地提交按钮。

Git 任务的 20 秒 fetch 复用仅限成功且远端状态已确认的结果，失败结果不缓存，重试必须重新执行。SSH 的 `kex_exchange_identification`、banner 交换失败和连接重置优先归类为网络连接错误，不能被 Git 通用输出中的“访问权限”误判为认证失败。并发限制只是可能原因，未经服务端日志确认不能认定为 `MaxStartups`。回归覆盖在 `internal/api/git_tasks_test.go`、`web/scripts/git-commit-workflow.mjs` 和 `web/scripts/unit.mjs`。

## 安卓主机列表

安卓主机页使用最小 76dp 的双行列表，主机名和 `用户@地址:端口` 各一行，长文本省略；IPv6 地址加方括号。左侧图标区分 SSH/RDP/VNC，右侧显示协议、48dp 文件快捷入口和更多菜单；连接中以同尺寸进度位替换更多按钮，避免行高和列宽跳动。整行点击打开现有连接选项，更多菜单支持复制完整连接地址。分组只在顶部筛选栏展示，不再逐项重复，tmux/普通模式保留在连接选项中。真机截图和构建日志放在 `artifacts/tmp/compact-host-list/`。

## 安卓创建 AI 会话

会话列表右上角 `+` 和 AI 页顶栏 `+` 打开创建向导：选择 SSH 主机、展开远端目录树并选定工作目录（支持在所选目录下新建子目录）、选择已检测可执行的 Agent、填写会话名（默认主机名）。主机凭据和 SFTP 继续复用现有接口，不修改主机的默认目录。创建 tmux 会话后等待 attached，再在 shell 内切换到选定目录并启动 Agent，确认前台 CLI 后自动保存账号隔离的 AI 绑定并打开对话。失败保留已创建的会话，可打开终端处理登录或首次启动提示；启动请求结果不确定时仅检查状态，避免重复创建或重发命令。

`GET /api/hosts/{id}/ai-tools` 检查 claude/codex 的 PATH 和 `$HOME/.local/bin` 可执行文件，反重力按指定路径 `/root/.local/bin/agy` 检测；不会执行工具来探测版本。`POST /api/sessions/{id}/ai-conversation/start` 接收 `{cli, directory}`，核对会话归属、前台为 shell、目录存在及工具可执行，再发送带转义的启动命令：Claude 为 `IS_SANDBOX=1 claude --dangerously-skip-permissions`，Codex 为 `codex --dangerously-bypass-approvals-and-sandbox`，反重力为 `TERM=xterm-256color /root/.local/bin/agy --dangerously-skip-permissions`。claude/codex 使用检测到的绝对路径。已运行同一 CLI 时只确认状态，不再次发送启动命令。

验收数据统一放在 `artifacts/tmp/ai-session-create/`。隔离后端实例使用独立数据库副本和部署 ID，实际验证三种工具的启动、所选工作目录和重复请求行为，测试结束关闭测试会话和实例。新接口需要与安卓 APK 一同更新服务端。

## 服务端 AI 任务中心

手机锁屏后仍需知道 Codex / Claude / agy 是“执行中、等待确认还是完成了”，因此状态追踪放在服务端：`internal/api/ai_tasks.go` 的 `aiTaskCenter` 由 `newAPI` 创建并 `start()`，`API.Close()` 先停任务中心再停 Telegram。任务中心不依赖手机前端，浏览器或安卓断开连接后仍按自己的节奏探测。

状态机为 `pending`（还没有可读记录）、`running`（本轮未结束）、`awaiting_input`（前台弹出了确认框）、`idle`（本轮结束）、`unavailable`（终端断开或前台不是 AI CLI）、`error`（无法读取远端记录）。探测复用对话链路已有的判定：`detectAICLI` 认前台进程，`BridgeDirectory` / `foregroundCLIDirectory` / `resolveAIProcessTranscript` 定位会话记录，`readAICLITranscript` 返回的 `aiTurnState` 决定本轮是否结束，只有 `running` 时才用 `ObserveInteraction` 抓屏并交给 `detectTerminalConfirmation` 判断是否在等确认。状态切换需稳定 1200ms（首次发现后 800ms 复检，未满则再等），一次抓屏失败或记录切换不会产生假通知。

轮询分档：`running` / `awaiting_input` 每 2 秒，`idle` 每 15 秒，其余 30 秒；单轮按等待时间排序取最多 6 个会话、4 个并发探测、单个探测 8 秒超时，单用户最多同时监控 8 个会话，24 小时没有客户端打开即回收。打开 AI 对话 WebSocket（`/ws/sessions/{id}/ai-conversation`）会调用 `touch` 自动登记该会话，用户不需要额外点“监控”；连接存活期间的 `ping` / `sync` / `interaction` 消息会调用 `seen` 刷新在线时间，所以只要对话页开着，45 秒静默窗口就不会在浏览过程中过期。

接口：`GET /api/ai/tasks` 返回当前用户的快照列表（按等待确认、执行中、错误、等待首条消息、空闲排序），`POST /api/ai/tasks` 传 `{sessionID, notifyTelegram}` 手动登记（会话必须已连接终端），`DELETE /api/ai/tasks/{id}` 移除，`GET /ws/ai/tasks` 先下发 `{type:"tasks", tasks:[...]}`，之后每条变更推送 `{type:"task", task:{...}, previous:"..."}`。推送按账号隔离，不会把别人的会话状态发给当前连接。

Telegram 通知只在“有人需要回来处理”时发送：`running → awaiting_input`、`running/awaiting_input → idle`、`running/awaiting_input → unavailable`，且最近 45 秒没有客户端打开该会话（`aiTaskQuietWindow`），避免用户正盯着屏幕时重复打扰。通知由 `noticeLoop` 从有界队列异步投递，不阻塞探测。`internal/telegram/ai_tasks.go` 负责格式化：等待确认显示确认标题，完成显示本轮耗时和最后一条回复（剥离 `<thinking>` 等推理块、压成一行、上限 200 字），会话结束提示任务可能被中断；消息带“打开终端”按钮，深链为 `/workspace?session=<id>`。Telegram 不提供“批准/拒绝”按钮：确认框是终端 TUI，选项随 CLI 版本和上下文变化，按钮无法可靠复现按键序列，通知只负责把人叫回会话。

偏好存在 `telegram_ai_tasks(user_id, enabled)`，没有记录时默认开启，绑定的 Bot 关闭、未绑定或用户关闭时通知退化为空操作。`PUT /api/telegram/ai-tasks` 传 `{enabled}` 修改，`GET /api/telegram` 的响应新增 `aiTasks` 字段供设置页回显。回归测试：`internal/api/ai_tasks_test.go`（分档、排序、防抖、瞬时抖动、静默窗口、按用户隔离、消息摘要截断）与 `internal/telegram/ai_tasks_test.go`（默认开启、开关持久化、耗时格式、按钮深链、Bot 关闭时不发送），日志放在 `artifacts/tmp/ai-task-center/`。

## Web Agent 完善计划

本节区分当前已实现的轻量执行循环与后续开发计划，后续阶段表中的能力仍待实施。范围是 Web 自建 Agent，继续复用现有 SSH 连接与终端接口，不引入 Codex app-server，不改变现有 Codex / Claude Code / agy 会话通路；第一阶段不增加多 Agent 协作，页面保留当前整体排版。

### 当前实现与主要不足

Web Agent 的前端位于 `web/src/components/AgentDialog.vue`，服务端入口位于 `internal/api/agent.go`，模型请求与 SSH 执行位于 `internal/agent/`。它通过配置的兼容 OpenAI 的 `/chat/completions` 接口调用模型，提供 `run_ssh_command` 工具；应用按“每次询问 / 危险询问 / 全部允许”处理命令，执行后将结果反馈给模型继续处理。普通主机命令使用 Agent SSH 通道，绑定终端的命令使用现有终端执行接口。

当前主要依靠 Shell 完成文件操作，缺少专用的文件读取、搜索和补丁工具。模型历史默认最多保留 40 条归一化消息，单条最多 32,000 字节，超出时截断；轻量执行循环会在每轮请求中单独保留原始任务目标，完整历史仍未持久化。Web Agent 的这组历史限制与终端 AI 对话的 160 条推理过程限制是不同问题。

### 已实现：轻量服务端执行循环

首轮按简单终端任务收缩范围：新增 `internal/agent/run.go` 与 `internal/api/agent_run.go`，在当前连接内完成“模型分析 → 顺序执行命令 → 回传结果 → 继续处理”。不增加任务队列、多 Agent 或任务数据库。服务端 WebSocket 的 `ready.taskLoop` 声明能力，支持时 Web 发起单个 `run` 请求，由服务端推动后续轮次；旧服务端继续使用原有前端流程，使用新循环需要同时更新服务端与 Web。

- 每轮模型请求保留原始目标。模型只描述下一步时会继续推进；通过 `finish_task` 明确结束并提供验证说明，通过 `ask_user` 请求确实缺少的信息。验证说明来自模型与执行记录，尚未实现独立的通用验收器。连续三轮只有文字、未调用操作或结束工具时明确标记无法继续，不显示为完成。
- 同一用户、同一主机只允许一个新流程执行，任务内命令串行处理。服务端按选定的三档权限重新判断命令；审批只提交当前命令标识与允许/拒绝，不接受浏览器替换待审批命令。拒绝结果会反馈给模型，要求尊重决定并继续其他已授权步骤。
- 模型连接中断、429 或服务端暂时错误最多请求三次；模型请求单次超时五分钟。命令明确返回非零退出码时将失败结果交给模型继续处理；SSH 传输错误、丢失结束确认等情况标记需要核查，停止后续操作，不自动重发命令。
- Web 显示执行中、等待确认、等待补充信息、完成、失败、需要核查、停止及中断等状态，并提供停止按钮。停止会取消后续流程和当前 SSH 通道等待，不保证远端子进程已终止，不回滚已经执行的操作。
- 执行循环仍与 WebSocket 生命周期绑定，关闭网页、断线或服务重启后不后台续跑。浏览器保留最近展示记录，重新打开未结束的任务时标记中断，清除失效审批，不自动重放命令。后台恢复、持久化调度和文件专用工具留到后续阶段。

回归入口：`go test ./internal/agent ./internal/api`、`npm --prefix web run typecheck`、`npm --prefix web run test:agent-task`，旧流程兼容回归为 `node web/scripts/agent-approval.mjs`；浏览器测试可用 `CHROMIUM_PATH` 指定 Chromium。覆盖多步推进、权限与审批隔离、拒绝、停止、模型重试、命令结果未确认、断线及桌面/窄屏布局。

### 后续阶段一：持久化与文件工具

| 优先级 | 开发内容 | 预期行为 |
| --- | --- | --- |
| 第一批 | 服务端任务调度与持久化 | 服务端保存任务目标、步骤、命令、执行状态和结果；网页负责发起、订阅与恢复展示。刷新或断网不会依赖浏览器定时器推进任务，重连后能够读取实际状态。 |
| 第一批 | 文件搜索、读取与补丁工具 | 增加按目录搜索、按范围读取文件和应用补丁的工具，明确返回路径、行号、结果范围及是否截断；修改前展示差异，提交补丁时校验文件版本，防止覆盖外部修改。 |
| 第一批 | 执行串行化、工作目录与停止 | 同一终端的命令串行执行，每次操作记录目标主机、终端和工作目录；停止操作区分取消模型请求、停止调度与终止远程进程，明确报告实际结果。 |

任务和步骤需要稳定的标识，并区分待执行、执行中、等待审批、已完成、失败、取消和结果待核验等状态。请求超时或连接断开后，不能把“未收到结果”视为“没有执行”；应先核查执行状态或远端结果，无法确认时保留待核验状态，避免重复发送有副作用的命令。幂等控制必须在服务端落实。

文件工具继续使用当前用户的主机访问权限和 SSH/SFTP 能力。命令通过绑定终端执行时，沿用前台程序检查与输入互斥，不能向正在运行的 AI CLI 或其他交互程序误发 Shell 命令。工具参数、远端路径和辅助脚本参数必须安全传递。

### 后续阶段二：上下文、工具协议与过程展示

| 优先级 | 开发内容 | 预期行为 |
| --- | --- | --- |
| 第二批 | 完整保存工具调用与结果 | 保存模型返回的工具调用标识、参数、执行结果、退出码和错误；后续请求按供应商支持的标准工具消息格式回传，使调用与结果一一对应。 |
| 第二批 | 长任务上下文管理 | 持久化完整历史，在模型窗口内保留任务目标、约束、关键结论、修改文件清单及最近必要结果；摘要和截断明确标记，较长输出按需读取。 |
| 第二批 | 执行过程与文件变更展示 | 在现有页面内显示当前步骤、命令原因、执行结果、失败原因和文件差异；支持查看完整输出及按步骤重试，重试前再次检查执行状态。 |

权限继续使用现有三档策略，同时增加具体操作范围检查，例如当前项目目录的文件修改权限与主机配置修改权限分开判断。审批与范围限制统一由服务端执行，不能只依赖前端隐藏按钮或模型提示词；修改工具与 Shell 命令遵守同一套权限策略。

### 后续阶段交付与验收

后续阶段一的目标为持久化服务端任务调度、文件搜索/读取/补丁工具和执行状态恢复。命令串行化、工作目录记录、停止语义及服务端权限检查是这一阶段的基础要求；第二阶段的上下文和界面扩展后续实施。

验收应覆盖：执行期间刷新或断开网页后能恢复状态；请求重试不会重复执行同一步；执行结果不确定时先核验；文件被其他客户端修改后补丁提交被拒绝并展示冲突；停止操作准确反映远端进程是否仍在运行；不同账号、主机、终端和任务的数据互不混入；绑定终端正在运行其他前台程序时不会误发命令。检查日志与复现数据放在 `.tmp/<任务名>/`，构建产物放在 `dist/`。

## 本地运行

在项目根目录准备配置并启动后端：

```bash
cp .env.example .env
VELIN_ADDR=127.0.0.1:8080 go run ./cmd/velin
```

在另一个终端启动前端，访问 Vite 输出的地址：

```bash
npm --prefix web ci
npm --prefix web run dev
```

纯 HTTP 本地开发需在 `.env` 中设置 `VELIN_COOKIE_SECURE=false`。首次启动的管理员凭据由启动日志说明，首次登录需修改密码。

## 检查与构建

在项目根目录执行：

```bash
go test ./...
go vet ./...
npm --prefix web test
npm --prefix web run build
```

生产构建包含 TypeScript 类型检查。

## 浏览器回归

终端历史、远程桌面恢复、标签关闭和首次连接的浏览器回归检查（需要 Chromium，可用 `CHROMIUM_PATH` 指定路径）：

安装 `tmux` 和 Python 3 后，终端检查还会验证真实 tmux 输出在浏览器中的历史行序和反复滚动；缺少这两项时会提示跳过该部分。

```bash
cd web
npm run test:terminal
npm run test:terminal -- --windows
npm run test:desktop
npm run test:dialogs
npm run test:auth
npm run test:sessions
npm run test:connections
```

会话可通过双击标签名称、标签或终端窗格的右键菜单，以及会话管理中的操作菜单重命名。名称为 1 到 80 个字符，通过现有会话接口保存；分屏菜单只修改所点窗格对应的会话。终端程序发出的 OSC 标题单独用于标签提示，不覆盖保存的名称。`npm run test:sessions` 同时验证名称持久化、重复主机名、分屏目标、保存失败和自动标题隔离。

## Windows 打包

Windows GUI 使用 Wails 构建，在项目根目录先构建要内嵌的网页资源：

登录、首次改密与锁屏在浏览器和 Windows WebView2 中共用同一套 Vue 页面。认证样式集中于 `web/src/styles-auth.css`，使用独立的黑灰配色，工作区主题偏好不覆盖认证页面。锁屏中央显示简洁指针钟表、24 小时制时间、锁定状态和点击解锁提示；时间取自当前设备，每秒更新，切回页面时立即校准，退出锁屏后清理计时器。点击提示以轻微呼吸和圆环波纹循环引导，点击屏幕或按 Enter / Space 通过上移、淡入与模糊过渡展开 PIN，Esc 反向收起并清空输入。PIN 验证成功后，遮罩向上揭开、表单淡出，露出工作区；验证失败保持锁屏。减少动态效果偏好会关闭过渡和循环动效。切换账号入口位于 PIN 界面，焦点限制在遮罩内，底层工作区使用 `inert`。验证、限流、自动锁定及跨标签页信号继续复用原服务端流程。Windows 首次启动的管理员凭据提示位于 `desktop/dist/index.html`，保持同样的表单和配色。现有项目没有开放注册接口，账户仍由管理员创建。

登录会话与安全令牌 Cookie 按部署 ID、请求域名和端口生成独立名称，只设置当前主机的根路径 Cookie，不设置父域 `Domain`。相同域名指向同一实例的内外网入口共用登录状态；不同域名、端口或实例分别登录，退出只清理当前范围的 Cookie。新命名不再读取或删除旧 Cookie，避免历史路径、Secure 属性和其他实例的 Cookie 干扰；升级后需要重新登录一次。反向代理须原样传递 `Host`（Nginx 使用 `proxy_set_header Host $http_host;`，保留非默认端口），所有 API 和 WebSocket 路径保持一致，不能缓存 `/api/csrf`。登录后通过 `/api/auth/me` 确认 Cookie 已生效，再进入工作区或首次改密页；改密页遇到会话失效会返回登录页。

内网 Web 代理可在同一域名下代理另一个 Jeex Terminal：`/workspace` 访问当前控制台，`/login?__velin_web_service=<服务 ID>` 访问所选内网服务。目标返回的 `velin_session*`、`velin_csrf*` 等保留名称使用独立的代理 Cookie 名称保存，按服务、所属用户、入口域名与端口、目标地址隔离，转发到该目标时恢复原名；当前控制台 Cookie 不会转发或被覆盖。代理登录 Cookie 保存在各自浏览器，不使用服务共享 Cookie 缓存。更新须应用在发起代理的 Jeex Terminal 实例，之后从“内网 Web”重新打开目标服务；无需先升级被代理实例。后端回归覆盖当前控制台及两个被代理 Jeex Terminal 的同时登录、地址栏标记、代理重连和分别退出。

`npm --prefix web run test:auth` 使用隔离的 API 数据验证验证码、双因素认证、改密确认、手动 / 闲置 / 刷新恢复锁屏、错误 PIN、焦点限制、键盘和窄屏布局，并验证 Windows 初始账户提示、登录 Cookie 未保存及改密会话失效的处理。后端测试覆盖存在历史 Cookie 时的登录、首次改密、访问工作区和退出流程。截图写入 `artifacts/auth-redesign-20261031/`；浏览器检查不能替代 Windows 真机 WebView2 验收。

```powershell
npm --prefix web ci
npm --prefix web run build
go install github.com/wailsapp/wails/v2/cmd/wails@v2.10.2
wails build -platform windows/amd64 -clean -m -s -skipbindings -skipembedcreate
```

产物为 `build/bin/velin-web-ssh.exe`。

Windows 客户端使用同一个 EXE：启动选择页及服务管理面板位于 `desktop/dist/launcher.html`，完整工作区继续使用现有网页，初始凭据页保留在 `desktop/dist/index.html`。服务管理逻辑在 `internal/desktopservice`，Wails 绑定及当前用户开机自启在 `desktop_launcher_windows.go`。

服务由同一 EXE 的内部工作进程运行，管理窗口通过专用管道获知就绪、停止服务。管理窗口退出或意外消失时，管道关闭，工作进程随之停止。服务重启会重新初始化后端并释放旧监听端口；监听失败会直接显示错误。窗口模式继续使用回环地址和空闲端口。

```powershell
go test -tags desktop,production .
.\packaging\windows\smoke-desktop-worker.ps1 -Executable (Get-Item build/bin/velin-web-ssh.exe).FullName
```

`go test -race ./internal/desktopservice` 验证进程启停、重启、启动超时、异常退出、退出清理、初始凭据失效、密码策略与登录会话撤销。`npm --prefix web run test:launcher` 验证实际管理页面的模式选择、启停、失败重试、自启设置回滚、密码表单、最小化和退出确认。Windows CI 使用实际 GUI EXE 以内部工作进程模式检查内嵌网页、HTTP 登录、端口冲突、密码重置和管道退出，同时验证 Windows 启动项的保存与删除。

fnOS 原生包构建见 [fnOS 打包说明](../packaging/fnos/README.md)。

## 更新 README 截图

先在独立演示实例中连接真实 SSH 会话、设置分屏并运行要展示的命令。截图脚本登录该实例，直接截取现有工作区，使用真实 API 和终端输出。

在项目根目录执行（Bash）：

```bash
export VELIN_SCREENSHOT_URL=http://127.0.0.1:8377
export VELIN_SCREENSHOT_USER=demo
read -rs -p '演示账号密码: ' VELIN_SCREENSHOT_PASSWORD
export VELIN_SCREENSHOT_PASSWORD
npm --prefix web run screenshot:readme
unset VELIN_SCREENSHOT_PASSWORD
```

需要 Chromium，可用 `CHROMIUM_PATH` 指定路径。默认生成 `.github/assets/velin-workspace.png`（1600 × 960）；用 `VELIN_SCREENSHOT_OUTPUT` 可修改输出位置。

## 发布

发布分成服务端 `v*` 与 Android `android-v*` 两条独立通道，互不覆盖版本号。完整流程、标签约定、签名密钥、发布后校验与旧版本清理见 [发布流程](release.md)。开发侧只需要记住三点：

- 服务端 `v*` 只发布 Docker 镜像与 Windows EXE，`checksums.txt` 里也只有 EXE；飞牛 `.fpk` 不再随版本发布，需要时执行 `packaging/fnos/build.sh` 本地构建后手动分发。
- Android 用 `android-v*` 单独发布，版本号由标签经 `JEEX_VERSION_NAME` 注入，签名密钥来自仓库 Secrets。
- 两条线的应用内更新各自只跟随自己的标签线：服务端跳过 `android-v*`，Android 优先 `android-v*`。

## Android 客户端（mobile2）

新客户端位于 `mobile2/`（Kotlin + Jetpack Compose，包名 `app.jeex.terminal`），发布包固定用 release 构建：

```bash
cd mobile2
ANDROID_HOME=/opt/android-sdk ./gradlew :app:assembleRelease --no-daemon
```

产物为 `mobile2/app/build/outputs/apk/release/app-release.apk`（R8 混淆 + 资源压缩），交付副本和校验文件放在 `dist/android/`。签名从 `JEEX_KEY_PROPERTIES` 指向的属性文件读取，默认 `/root/velin-release/key.properties`（证书 `CN=Jeex Terminal`）；文件缺失时会退回调试签名，只适合本机验证。正式签名与调试签名不同，旧安装首次切换正式包要先卸载。验证 release 运行时可以先复制一份重新用调试证书签名安装，这样不影响已登录的数据。

真机联调时 ADB 可能被 scrcpy-web 占用（默认 5037 看不到设备），改用 `ADB_SERVER_SOCKET=tcp:127.0.0.1:5038 adb ...`。截图、日志和测试库副本留在 `artifacts/tmp/mobile2-terminal-crash/`。

界面与交互约定：

- 后台运行 → 后台常驻：用户开启“持续后台运行”后，同时开启现有任务监控前台服务，取消 30 分钟闲置退出。普通模式使用前台通知、`START_STICKY`、现有连接重连，并提供电池优化豁免入口；仅在有终端或活跃任务且应用完全处于后台时持有 CPU/Wi-Fi 锁，CPU 锁以 10 分钟超时续期，停止时释放。Android 14+ 持续模式声明并使用 `specialUse`，普通监控保留 `dataSync`；切模式重建服务以免累计 FGS 类型。常驻保护已有终端连接所在进程；进程重建仅恢复状态监控，不在后台打开终端或接管输入，用户回到页面后恢复终端。
- Root 自动检测先查找 `su`，仅在开启常驻/Root 守护时通过 `su -c 'id -u'` 验证实际授权。拒绝、超时、缺少 `su` 或守护安装失败都保留普通常驻。守护脚本和锁放在 `/data/adb/jeex-terminal/<Android用户ID>-<包名>/`，应用私有 `noBackupFilesDir/resident/enabled` 是启停开关，心跳文件每分钟更新。守护每 20 秒检查进程与心跳，异常仅调用非导出的 `AiTaskMonitorService`；单实例 PID 锁和命令行校验防止重复守护/误杀，启动时尽力将守护自身移出应用 cgroup，避免随应用一起被回收。不修改全局省电、SELinux 或 OOM 配置。
- `/data/adb/service.d` 存在时安装对应包名和 Android 用户的开机脚本，等待开机完成及凭据存储解锁后启动守护；其他 Root 管理器和普通模式通过 `BOOT_COMPLETED`/`MY_PACKAGE_REPLACED` 恢复已启用的服务。Root 仅为本应用添加 Doze 白名单，记住是否由 Jeex 添加；关闭 Root、关闭后台连接、退出登录时，先同步删除私有启用开关，再清理守护和开机脚本，且仅撤回 Jeex 自己添加的豁免。用户在系统设置中已有的豁免保留。Root 测试用临时目录和模拟 Android 命令验证恢复、互斥及清理，不向开发机的系统 cgroup 或 `/data/adb` 写入；实际 Root 设备仍需验证厂商/Root 管理器兼容性。
- 会话画中画：设置 → 会话小窗可启用“切到后台自动小窗”，默认关闭；仅当前终端或 AI 对话可自动进入，列表、设置及锁定状态不触发。终端菜单和 AI 顶部下拉菜单提供“进入小窗”。Android 12+ 保留系统 `setAutoEnterEnabled`，同时在所有系统版本的 `onUserLeaveHint` 中再显式调用一次 `enterPictureInPictureMode`，兼容忽略自动进入策略的厂商 ROM；显式进入失败会在设置页显示原因，并提供系统画中画设置入口。小窗显示会话名、状态和最近输出，点击系统展开按钮返回；原页面保持组合和原尺寸测量，保留草稿、附件及阅读状态，并避免因小窗尺寸重新调整远端终端。此功能不依赖服务端更新，不替代后台监控，也不承诺系统关闭小窗后的持续保活。
- 首页底部为悬浮胶囊导航（会话 / AI / 主机 / 设置），内容区预留导航高度。AI 对话是独立全屏页面，进入后隐藏导航条，系统返回和顶栏返回都回到会话页。
- 会话页只列活跃会话，按更新时间倒序，标题显示“N 个活跃 · 服务器”。
- AI 页输入区为悬浮卡片：`+` 菜单提供粘贴文字和 Enter 发送 / 换行切换（偏好存于 `jeex_terminal` 的 `aiEnterSends`），可展开为全屏草稿编辑；发送后保持焦点，任务执行时同一位置换成停止按钮。
- 终端“更多”菜单提供“粘贴文字”和“发送图片”：图片压缩为 2048px PNG 后写到当前项目目录下的 `clipboard/`（目录自动创建，取名 `clipboard-<时间戳>-image.png`），再把绝对路径粘贴给 AI，避免 Codex 读取系统剪贴板图片时因缺少 X11 报错。项目目录先取 SFTP 的当前路径，取不到时退回 `aiInfo` 的目录；两者都拿不到就报错提示，不再盲目写 /tmp。
- 终端会话要等 `TerminalView` 完成布局后按真实行列数创建；状态条和只读提示为覆盖层，不改变视口高度，避免 TUI 布局错乱。
- AI 对话顶栏随滚动动态收起：向新消息方向滚动时折叠会话栏，往回滚动立即展开；程序自身的自动滚动、视口高度变化和收起动画都会短暂屏蔽，避免来回抖动。
- 终端拖动选择由 `web/src/terminalSelection.ts` 的 `ScrollingSelection` 统一绘制：范围没变化时不重复写选区，输出重绘后会在按住拖动期间强制重画高亮；`trackApplicationClick` 只读取当前文本，不再额外触发一次选区写入，避免拖动时高亮反复闪烁。
- 选区复现用 Playwright 无头 Chromium 挂载 xterm 与 `ScrollingSelection` 做拖拽测量：`artifacts/tmp/web-selection/harness.ts` 是场景页，`repro.mjs` 逐帧统计选区范围、画布哈希和 select/clear 调用次数，截图同目录。修复前一次拖拽有 49 次选区写入（`trackApplicationClick` 与 `move` 各写一遍），修复后降到 15 次，与不挂组件的纯拖拽一致。改动前的两个文件备份在 `artifacts/tmp/selection-fix/`，release 包真机验证截图和调试重签副本在 `artifacts/tmp/android-release/`。`npm run test:terminal` 里的 tmux 滚轮断言在本轮改动前就已失败（`git stash` 去掉选区改动后复跑确认），与选区改动无关。
- AI 执行状态由服务端实时读取 CLI 的 resume 记录判定，客户端不缓存会话状态：每次进入对话都重新读取，离开再回来仍显示真实的执行中 / 空闲。Codex 依据 task_started / task_complete / turn_aborted，Claude 依据 stop_reason（end_turn 结束、tool_use 继续）。1MB 尾部窗口里没有边界记录时，服务端向前回扫最多 4MB（冷启动 8MB）找最新边界；窗口内没有消息时先扩大读取，避免长输出把状态或内容挤出窗口。对应测试为 session_ai_turn_state_live_test.go。界面上共三层：头部状态胶囊（执行中 / 待确认 / 空闲，执行中按最后一条用户消息的时间计时）、消息流末尾的输入指示气泡、输入框上方的执行条（含计时和中断）。发送成功到 CLI 记录任务开始之间仍按执行中显示，收到回复或中断后释放。
- AI 消息按增量同步：发送后保留 since / after 游标，不重置签名，只拉取游标之后的新增行；合并逻辑在 AiTranscriptMerge.kt，覆盖追加、改写替换、乐观气泡折叠，由 AiTranscriptMergeTest 单元测试保证。
- AI 对话消息流里展示执行过程：服务端把 `thinking` 块和工具调用整理成 activity 条目，按 messageID 归属到对应回答；agy 从 transcript 的 `PLANNER_RESPONSE` 读取 `thinking` 与 `tool_calls`（`formatAgyToolCall` 输出可读标签），Codex / Claude 使用各自的 thinking 与 tool_use 块。客户端用可折叠分组渲染，未归属的条目显示在消息流末尾，正在执行时与输入指示气泡并存。
- AI 页先绑定会话再对话：绑定页按主机筛选活跃会话，卡片展示工具徽标、会话标题、主机地址、CLI 名称和目录，点“绑定”后进入对话；已绑定的会话在管理页显示“进入”。绑定记录持久化在 jeex_terminal 的 aiBindings|<serverUrl>|<username>，按 lastUsedAt 排序，再次进入直接打开最近使用，顶栏下拉可切换、可解绑；会话结束后显示“重新绑定 / 解绑”，不再进入空白页。
- AI 对话改为逐字呈现：服务端不再从终端画面抓取草稿（`extractAILiveDraft` 及测试保留为离线工具），改为客户端收到新落盘的助手消息后按字符逐步展开，带光标脉冲，展开期间自动滚动到底部；历史消息和重新进入会话时直接整段显示，不重播动画。运行态轮询间隔回到 200ms，确认提示仍按快慢两档单独刷新。
- AI 头部的项目目录可点击：点一下直接打开文件管理器，并以该目录为起点；`sftpList` 在没有显式 path 时按 session 取工作目录（先 `BridgeDirectory`，前台是 AI CLI 时优先 `/proc` 里该 CLI 进程的 cwd），取不到才回退到 home。安卓路由把 `initialPath` 透传给文件页，文件页首次加载就用它。
- 模型切换面板的型号列表高度上限 300dp、默认滚到当前选中项，并用嵌套滚动隔离挡住 ModalBottomSheet 的纵向拖拽，列表可以正常滑动而不会把弹层拖走。
- 安卓 AI 消息气泡改用 `AiMarkdown.kt` 渲染：支持标题、段落、围栏代码块（可横滚）、引用、有序 / 无序列表与任务列表、水平分隔线，以及行内粗体、斜体、删除线、代码和链接；链接可点击打开，表格与未知语法按纯文本折行展示。解析测试在 AiMarkdownTest.kt。
- Codex 模型目录不再丢弃带斜杠的 slug：此前把 `/` 前缀当成其他 provider 的别名过滤掉，导致部分账号在模型切换面板里看不到可用型号；现在只按 `visibility` 过滤，最终是否可用交给 CLI 判断。
- AI 会话用量：服务端读取当前 transcript 里逐轮累加的 token 与费用字段，汇总成 input / cached / cacheWrite / output / reasoning / total 六项并在 WebSocket 的 `usage` 中下发；已知模型族按每百万 token 单价换算，未知模型只显示真实 token 数、不编造价钱，估算值带 `estimated` 标记。流式接口和轮询接口都会返回，客户端在对话页展示。
- 思考标签拆分：Codex / agy / Claude 的部分记录把推理写在回复正文里，服务端用 `splitThinkingTags` 拆出 `<think>`、`<thinking>`、`<thought>` 块（含流式中未闭合的尾巴），放入 activity 的 summary，正文只留可见回答；纯推理消息不再出现在历史气泡里。
- 首页点“+ 新建会话”会提前预取主机列表并缓存，只有读取失败且没有缓存时才显示错误，避免每次打开都闪一下加载态；新建页背景与首页保持一致。
- 应用版本与发布标签保持一致：`mobile2/app/build.gradle.kts` 里的 `appVersionName` 跟着 Git 标签走（`v0.3.82` → `0.3.82`），`versionCode` 由版本号推导，保证每次发版都单调递增。设置页的“检查更新”直接读 GitHub 最近 10 条 Release，取最新一条带 APK 资源的稳定版本，与本机版本做语义比较，因此两边版本号必须同步改。
- 更新器只接受 GitHub Release 里的 APK 资源，下载到 `cacheDir/updates/`，通过 FileProvider 交给系统安装器；首次安装需要用户授权“安装未知应用”，未授权时只提示、不自动跳转。下载按 `Content-Length` 校验长度，截断或错误内容不会进入安装流程。
- CLI 身份判定只看进程，不看会话名：扫描远端 /proc，tmux 会话用 pane_pid 限定前景进程组；同一 CLI 的 node 包装进程与原生二进制共享进程组，按进程组计数而不是进程数，避免把一条 Codex 当成两个进程而误判为歧义。
- 会话记录定位顺序：先读前景 CLI 打开的可写文件描述符（用 fdinfo 判断写权限）；Codex 0.174 在两次写入之间会关闭 fd，所以“单前景 CLI + 同目录唯一记录”时回退到最新目录记录。同目录存在多条记录时，用 /proc/<pid> 目录时间戳（即进程启动时间）排除 CLI 启动之前创建的旧记录，再取最新；仍无法唯一确定就报错而不是读取别人的会话。对应测试为 session_ai_process_fallback_test.go。
- Codex 新版把会话索引写进远端 `~/.codex/state_*.sqlite` 和 `logs_*.sqlite`，磁盘上不再有可枚举的 rollout 文件。此时服务端用一段只读 Python（`session_ai_codex_db.go`）打开最新的 state/logs 库，按 `cwd` + 会话启动时间匹配当前进程对应的 session path，SQLite 一律以 `mode=ro` URI 打开，路径与标识通过 stdin 传 JSON，不拼进 shell 或 Python 源码。解析失败或没有匹配时退回原有的文件描述符 / 目录扫描顺序，不会阻断对话。回归测试为 session_ai_codex_db_test.go。
- 目录扫描增加上限：同一目录下的历史归档最多检查 40 个候选，并提前跳过早于进程启动的记录，避免长期使用的目录把 8 秒的 WS 前台探测拖超时；一旦找到启动之后更新的最新记录就直接返回，不再因为“进程空闲超过 15 分钟”而漏掉当前会话。
- 目录以前景 CLI 进程的 cwd 为准：tmux 恢复后 pane_current_path 可能滞后于真实进程目录，info 与 stream 都额外读 /proc/<pid>/cwd 校正，保证记录按 CLI 实际目录匹配。
- CLI 在运行但当前目录还没有 resume 记录时（比如刚启动、还没发第一条），服务端返回 200 的空会话并标记 pending=true，客户端显示“对话已就绪，发送第一条后自动同步”，输入框保持可用；首条消息写入后记录自动出现，不再用“无法唯一定位记录”挡住用户。
- 进入对话时若终端未连接（后端重启等），客户端自动调用 restore 恢复连接，冷却 20 秒，避免多次重试打爆接口。
- agy（Antigravity CLI）消息从 transcript.jsonl 接入；agy / Codex / Claude Code 的终端确认通过 `/api/sessions/{id}/ai-conversation/interaction` 独立读取实时可见画面。已识别的命令、工具、URL、目录信任确认会返回 `awaitingInput=true` 和 `pending.kind=terminal_confirmation`，但仍为 `structured=false`，不冒充 ACP 原生审批请求。检测需要明确的提示标题、允许/拒绝选项和回车确认提示同时存在，兼容 Codex 的命令/编辑确认以及 Claude 的 Quick safety check，只检查当前视口，避免历史提示或普通回复误触发。
- 安卓 AI 对话活动期间每 2 秒检查这三个 CLI 的终端确认状态，优先显示“待确认”并自动打开原始终端画面弹窗；方向键、回车和 Esc 逐键发送到原会话，选择变化后重新读取，不自动批准或重发。顶栏保留“终端确认”图标作为未知提示格式的手动入口，也能直接打开终端。等待确认时暂停普通消息输入和模型切换。离开页面停止检查，再次进入重新获取当前画面；收起同一提示不会立即反复弹窗。
- 确认回传继续使用既有单次 requestID、30 秒有效期和画面 fingerprint 校验，防止跨用户、跨会话、过期和重复响应。指纹保留会话、前台程序、几何尺寸、输入时间和当前带样式画面（反色可能表示选中项），不再把重复重绘产生的字节偏移/输出时间当成新的确认内容；观察过程中有输出时再比较一次画面。选项、输入或连接变化仍拒绝旧按键；断网或结果不确定时不自动重试按键。回归覆盖三个 CLI 的确认提示、清屏后旧提示消失、等待确认优先于本地 pendingSend，以及原有交互身份校验。真实 CLI 验收包含 agy 目录信任的方向键/回车及重复请求拒绝、Codex 对 `/bin/true` 的提权审批提示识别、Claude 目录信任提示的拒绝回传；联调记录在 `artifacts/tmp/agy-confirmation/`。本机 `next-3.4` tmux 会使两个既有 capture-pane 集成测试崩溃，完整测试日志保留；排除这两个环境故障后的 API、terminal 和 sessionbridge 测试通过。
- Antigravity（agy）会话读取：不看 JSONL 文件名（每个会话都叫 transcript.jsonl），而是读运行中 agy 进程持有的 `~/.gemini/antigravity-cli/presence/<sessionId>.lock`（flock 写锁 + fdinfo 写权限）作为会话身份，再读 `brain/<sessionId>/.system_generated/logs/transcript.jsonl`。只取 USER_INPUT（剥掉 `<USER_REQUEST>` 外壳）与 PLANNER_RESPONSE；GENERIC 工具输出和 thinking 不进消息流。执行状态：USER_INPUT 与带 tool_calls 的 PLANNER_RESPONSE 视为执行中，工具输出记录（GENERIC）保持执行中，不带 tool_calls 的 PLANNER_RESPONSE 视为结束。刚启动、还没有 presence 锁的 agy 按 pending 处理（空会话可输入），首条消息写入后自动出现。对应测试为 session_ai_agy_test.go。
- 已知环境问题：192.168.0.28 上的 tmux 是 `next-3.4`，对 agy 这类 TUI 调 `capture-pane` 会让 tmux 服务端 SIGABRT；后端已用 tmuxCaptureSupported 把 `next-` 构建判为不可采集，应用自身不会触发，但手工在 tmux 里 capture 仍会崩。
- 终端页排版（对齐旧版 Flutter 客户端的交互骨架）：顶部为两行语义的常驻栏——返回键、会话名、带状态点的连接 / 只读 / 执行状态，右侧“接管”和“终端菜单”；无操作时不再插入会改变视口高度的状态条。底部为 56dp 操作条：左侧“输入”键打开独立输入面板，中间是可横向滚动的固定快捷键条（默认 Esc / Tab / Ctrl+C / ↑ / ↓ / ← / →，右缘渐隐提示可滑动，点“快捷键”图标可增删，偏好存 `jeex_terminal` 的 `terminalShortcuts`），右侧依次是选择文本、全屏。输入面板单独占一条：快捷键行 + 收起键 + 输入框（`+` 菜单在框内，含粘贴、回车发送 / 换行、快捷键、发送图片）+ 独立发送键；回车发送偏好存 `terminalEnterSends`。多行内容在远端未启用 bracketed paste 时先二次确认。
- 终端页的选择与全屏：长按终端或点底栏“选择文本”进入选择模式，底栏换成“退出 / 复制 / 粘贴”，并关闭 Termux 自带的浮动 ActionMode，避免两层菜单重叠；选择起点会自动寻找附近非空字符，避免落在 TUI 空白行导致空选区。全屏模式隐藏顶栏和底栏，只保留右上角的输入 / 菜单两个浮动按钮，系统状态栏与手势条留白；返回键按“确认框 → 快捷键面板 → 会话信息 → 菜单 → 选择 → 全屏 → 输入面板 → 退出终端页”的顺序逐层后退。
- 终端滚动：输出到达时不再把视口强制拉回底部，而是按 emulator 的滚动计数补偿 `topRow`，用户翻历史时不会被新输出拽走；回到最底部后自动恢复跟随。字号在首次布局时按目标列数（56 列）自适应换算（8–20sp，可随屏宽回升），字体为内置 DejaVu Sans Mono + Noto Symbols 2 回退（补 ⏵ 与盲文 spinner），视口留 4dp/2dp 边距并 navigationBarsPadding，Scaffold 与整页背景都刷成 #0E0F14，避免底部出现浅色导航带；终端页强制深色 Material 主题，浅色外观下菜单和对话框也不会变白。字号自适应只做一次（偏好 `fontFitColumns`），之后用户缩放优先。
- AI 对话顶栏为两行语义：第一行导航（标题 / 切换 / 刷新）随滚动收起，第二行状态（工具名、目录、执行中 / 空闲）常驻；输入框上方不再单独显示运行状态条，执行与中断入口已由输入框右侧按钮承担。
- AI 对话控制面板（模型 / 推理强度 / 上下文 / 账号额度）：状态行右侧胶囊显示“模型 · 强度”，点击打开底部面板。GET `/api/sessions/{id}/ai-conversation/controls` 返回 `sessionId、directory、record、cli、model、modelSource、effort、efforts、models[]、used、window、reason`；POST `/api/sessions/{id}/ai-conversation/control` 接受 `{action: model|effort|compact, model, effort}`，由服务端把对应斜杠命令写进正在运行的终端，改动作用在真实 CLI 进程上，不另起会话。两类响应都带会话归属，安卓端只接受“终端会话 ID + CLI + 目录 + 记录 ID”与当前页一致的结果；切换目录或记录时会立即清空模型缓存并换代作废旧请求。Codex 的当前模型优先解析 TUI 底部即时状态行（如 `GPT-6.1-Sol medium fast · ~ · task`）和 `Model changed to …` 回执，因为 `/model` 会立即更新画面、但下一轮请求前不会写入 transcript；同目录有多条 Codex 记录时仍可从画面显示当前模型，只有历史/上下文需要先选定记录。Codex 模型目录先查服务器账号级内存缓存，命中后不再重复通过 SFTP 传输 `models_cache.json`；`codex`、`agy` 模型目录和 `agy usage` 都按远端用户 + 主机共享缓存，新的终端会话不会重复执行慢速目录/额度命令，刷新失败时保留过期缓存兜底。安卓端对 Codex 在终端身份已知后立即请求模型，不再等待完整 transcript 首帧或额外 400ms；其他 CLI 仍等待来源确认。Codex 没有从终端画面或当前 transcript 读到模型时显示“未确认”，不得用 `~/.codex/config.toml` 全局默认值冒充当前会话模型。安卓端加载的缓存历史仅用于展示，实时首帧确认前不得用其中最后一条回复的模型充当当前模型。任务执行中（`turnState=running`）拒绝切换，返回 `ai_turn_running`。
- 反重力账号额度：controls 接口对 `agy` 额外执行 `agy usage --json`，解析 `command.data.groups[].buckets[]`，返回每周/5 小时剩余比例、禁用状态、重置时间和说明，字段为 `accountUsage`；查询失败只在 `accountUsageError` 返回，不阻断模型和上下文控制。服务端按终端 session 缓存两分钟，安卓对话页状态栏提供“额度”入口，控制面板按模型组展示进度条、百分比与重置时间。
- 控制命令语法：Codex 用 `/model <slug> --reasoning=<level>`（`/model <slug> <level>` 会被 CLI 拒绝），压缩用 `/compact`；Claude Code 用 `/model <alias>`、`/effort <level>`、`/compact`；agy 用 `/model <id>`、`/effort <level>`、`/compact`。把 `agy models` 里按强度拆开的 id（`gemini-4-neon-high`、`-xhigh`、`-medium`、`-low`）折叠成型号族（`gemini-4-neon`），族内可用强度放进 `models[].efforts`，面板只显示一行型号，强度由下方推理强度行选择；提交时服务端再用“族 + 强度”还原 CLI 接受的完整 id（如 `gemini-4-neon` + `high` → `/model gemini-4-neon-high`），响应里的 `model` 仍返回族 id 以便客户端保持选中态。没有强度变体的型号（如 `gemini-pro-orchestrator-*`）原样提交。写入方式为先写文本、再单独回车，避免 TUI 把“文本+回车”当成粘贴而停在输入框。`ultra` 仅 Codex 支持，Claude 与 agy 会被服务端拒绝。
- 模型显示名：CLI 记录里的裸 slug 不直接上屏。客户端把 `gemini-4-neon-high` 这类 id 拆成产品名 + 档位（`Gemini 4 Neon · 高`），`gpt-5.6-luna` 显示为 `GPT-5.6 Luna`，带 `provider/` 前缀时只取最后一段；目录里 name 字段本身是 slug 时也走同一套美化。输入框右侧胶囊再压缩掉厂商和代次（`Gemini 4 Neon · 高` → `Neon · 高`），保证窄屏不挤占占位文案。规则由 `AiModelLabelTest` 覆盖。
- 模型目录来源：Codex 优先读 `~/.codex/models_cache.json`，缺失时执行 `codex debug models` 兜底；只暴露不带 `provider/` 前缀的 slug，因为带前缀的别名属于其他 provider，当前会话会报 “model is unavailable”。Claude 提供 sonnet / opus / haiku 三个别名并附带记录里出现的自定义模型。agy 执行 `agy models`，按终端缓存 10 分钟；解析时按基础 id 去重并统计各族的强度，避免把同一个型号的 low/medium/high/xhigh 当成四个模型，`defaultEffort` 取 medium（没有 medium 时取该族最低档）。
- 上下文用量来源：Codex 取最新 `token_count` 的 `last_token_usage.total_tokens` 与 `model_context_window`；Claude 取最新 assistant 的 `usage` 四项之和；agy 取 `PLANNER_RESPONSE` 的 `input_tokens + cache_read_tokens + output_tokens`，窗口按模型估算（claude 5.5 与 agy 默认 1M，haiku 200K）。记录里还没有用量时，面板用模型目录的 contextWindow 作为分母并显示 0。压缩前有二次确认。
- Claude 的推理强度不能被 `~/.claude/settings.json` 直接证明为当前进程的实际值：环境变量、项目/托管设置和当次 `--effort` 都可能覆盖它。面板只读取当前 transcript 中无 sidechain 的 assistant 记录，以及本次 `/effort` 产生的 `<command-name>` / `<local-command-stdout>` 本地回执；没有会话级证据时显示未确认。命令回执本身不算“正在执行”，否则切换后状态会一直卡在执行中。
- 外观与配色：设置页“外观”三档（跟随系统 / 浅色 / 深色），偏好存于 `jeex_terminal` 的 `themeMode`（system/light/dark）；深色底 `#0D0F14`、主色 `#6EA8FE`，浅色底 `#F7F8FB`、主色 `#2F5FD0`，去掉早期发绿的配色；终端页无论外观如何都保持深色。退出登录使用低强调描边按钮，不再整块红底。
- 本轮 UI 细节：AI 头部与气泡使用 Codex / Claude / agy 的矢量厂商图标；模型胶囊位于输入框右侧、发送按钮左侧，输入行图标垂直居中，去掉外层横向底色；主机页顶部按分组显示筛选 tab；终端“更多”菜单每项带图标；文件管理为路径栏 + 隐藏文件开关 + 下拉刷新 + 文件操作 sheet（编辑 / 下载 / 重命名 / 压缩 / 解压 / 删除），编辑器带 If-Match 版本校验与脏标记；底部悬浮菜单选中态同时显示图标和文字，整体垂直居中；会话页新建按钮在右上角。文件下载改为边收边写进系统选择器返回的 SAF 目标流：此前先把字节落到 `cacheDir/jeex-download` 又把该路径 `mkdirs()`，等于把文件建成了目录，写入必然失败，SAF 侧只留下选择器刚创建的空文档；点“下载”时先把条目存进 `pendingDownload` 再关面板拉起系统保存框，回调不再去读面板关闭后必然为 null 的 `actionsFor`。`Content-Length` 与实际写入字节数不一致时抛 `download_incomplete` 并删除刚建的空文档，传输单独放宽到 180s 读超时。回归测试为 core/net/DownloadStreamTest.kt。
- ACP 结论：agy acp 是原生 stdio JSON-RPC，initialize 会声明 loadSession、request_permission、set_model、set_mode、cancel 等能力，是“手机审批沙箱申请、选模型、看工具调用流”的首选通道；2026-12-07 复测时真实登录态下 session/new 报 -32603、session/load 超时，接入前要先把 ACP 会话启动跑通（伪终端、独立 app-data 或锁冲突排查）；Codex 没有 ACP，只有 codex app-server（实验性 JSON-RPC）和社区适配器 @zed-industries/codex-acp；Claude Code 没有原生 ACP，只有 -p --input-format stream-json，社区适配器 @zed-industries/claude-code-acp 依赖 claude-agent-sdk 另起进程，和正在运行的 TUI 同时写会话有双写风险。因此审批/模型/工具流先接 agy 的原生 ACP。
- 主机页的增删改从 `HostsScreen.kt` 拆到 `HostEditorDialog.kt`：新建与编辑共用同一份表单（名称、地址、端口、用户名、认证方式），保存后刷新列表并保留当前分组筛选；删除在确认弹窗里执行，入口位于每条主机右侧的更多菜单。
- Android AI 后台监控运行在独立 `:monitor` 进程，Manifest 保持 `stopWithTask=false`、`START_STICKY` 和常驻前台通知。主进程通过非导出 Service + Messenger 同步认证快照、连接/任务状态、Activity 可见性和当前 AI 会话；监控进程只初始化服务所需组件，不创建完整 Compose/AppContainer。主进程解绑或死亡后监控进程恢复不可见状态，通知抑制不会残留。Root 看门狗精确检查 `:monitor`，不会因最近任务被划掉而误判服务死亡。系统“强行停止”仍会清除通知并阻止自动重启，这是 Android 平台限制。
- 常驻通知不只依赖 `setOngoing`：服务每 5 秒通过 `NotificationManager.activeNotifications` 检查自身 `8401` 通知，被系统或 ROM 单独移除后立即重新 `startForeground`；通知的 `deleteIntent` 和 `Service.onTaskRemoved` 也会请求恢复。修复了旧缓存逻辑在正文未变化时永远不再发布通知的问题。Root 守护使用 `setsid` 脱离应用会话并设置 `oom_score_adj=-1000`，每 10 秒检查 `:monitor` 与心跳，服务进程被划掉后可更快拉起。
- AI 会话列表、顶部会话切换下拉和对话消息头统一通过 `AiBrandIcon` 展示厂家图标：OpenAI/Codex、Claude、Google Antigravity、Gemini、OpenCode、Aider、Goose、Cursor 使用本地矢量或官方方形图标，未知 CLI 回退到通用机器人；不再在下拉中混用 Material 占位图标。
- AI 后台监控（设置 → 后台运行，默认关闭）：`AiTaskMonitorService` 是 `dataSync` 前台服务，开启后常驻一条低优先级静音通知并维持 `/ws/ai/tasks`；断线按 2s 起步、翻倍、封顶 60s 重连，25s 发一次 `ping`。收到 `awaiting_input` / `idle` / `unavailable` 时按类型使用独立的 `confirm_v2` / `complete_v2` / `interrupted_v2` 高优先级渠道，默认启用声音和振动，并带“打开会话”“静音本次”动作；不使用旧版可能已被系统静音的单一提醒渠道。Root 守护另设 `network-heartbeat`，仅当 WebSocket 连接/真实帧或 REST 快照成功时更新；服务进程心跳仍每分钟更新。网络心跳超过 120 秒且存在默认路由时，守护通过 `AI_MONITOR_RECONNECT` 让服务重建 WebSocket 并补拉快照，5 分钟内不重复触发。守护每 5 分钟重放本应用的 App Standby active bucket、RUN_IN_BACKGROUND/RUN_ANY_IN_BACKGROUND/WAKE_LOCK/START_FOREGROUND/BOOT_COMPLETED AppOps、后台网络白名单和黑名单移除；每项先记录原值，关闭监控时只恢复应用自己修改过的策略。设置页可分别关闭等待确认、任务完成、中断和退出三类提醒，偏好单独持久化；还提供“发送三类测试提醒”直接验证权限、各提醒渠道、声音和锁屏显示。后台监控开启期间在应用退到后台后持有受超时约束的 CPU/Wi-Fi 锁，回前台或停止监控时释放；同时注册默认网络回调，网络恢复或 Wi-Fi/移动数据切换后立即重连。WebSocket 之外每 15 秒拉取一次 `/api/ai/tasks` 全量快照，假连接或 Doze 丢包时仍能通过 REST 发现完成/中断状态，轮询不会覆盖请求期间更新的 WebSocket 帧。WebSocket 快照携带本轮 transcript 摘要 `turnSignature`；重连后即使客户端没收到 `running` 事件、前后状态都显示 `idle`，只要摘要出现新值就补发任务完成提醒。其他状态变化仍按断线前快照补发；首次连接只提醒当前已等待确认的会话，避免重放旧完成事件。提醒使用“会话 ID + 提醒类型”独立 tag，确认、完成和中断不会互相覆盖；状态和正文指纹阻止重复通知，新的确认标题仍会再次提醒。只有“当前正看着这个会话”才不弹（`AiVisibleSession` + `AppVisibility`），在别的标签页或后台都会提醒。应用在后台 30 分钟且没有执行中任务、也没有新状态时自动停止；Android 15 的 `onTimeout` 也会正常收尾。Android 13+ 同时检查 `POST_NOTIFICATIONS` 与应用通知总开关，权限被拒就不启动并给出说明；`startForeground` 失败或对应提醒渠道被关闭时回滚/报错，避免留下一个看似开启但收不到提醒的开关。登录失效（WS 401/403）自动停止，退出登录时一并停止。通知点击通过 `MainActivity` 的 `singleTop` + `EXTRA_SESSION` 回到 AI 标签页并直接打开该会话。通知渠道和权限检查在 `AiNotifications.kt`，协议解析与提醒判定在 `AiTaskMonitorProtocol.kt`；单测覆盖帧解析、断线重连补提醒、分类开关、渠道/tag 隔离、静音与“正在看”判定、标题/正文和耗时格式。
- AI 对话推理与工具执行步骤：卡片可单击展开/收起；展开后双击卡片立即收起。会话级 `AiReasoningExpansionState` 统一记录展开状态，只要当前窗口仍有展开项，输入区上方中央显示一个 36dp 悬浮收起图标，点击一次收起全部；无展开项时隐藏。按钮与右下角“回到底部”分开，不改变消息 key、列表索引或历史锚点。
- AI 输入框使用系统输入法输入文字；语音输入由输入法提供，App 不提供独立语音按钮、不调用系统语音识别服务，也不申请麦克风权限。
- 终端手感三项：① 菜单新增“搜索输出”，在回滚缓冲区里按关键字搜索（`TerminalBuffer.getLineText` 暴露单行文本，`searchTerminalRows` 新到旧最多 200 条），点结果把视口定位到对应行，命中在历史里时同时退出跟随；② 单击屏幕上的 `http(s)` 链接直接用浏览器打开（`urlAtColumn` 按列命中链接，`TerminalView.getColumnAndRow` 给出单元格），菜单里可关掉“点击链接直接打开”以免点到 TUI 里的网址；③ 双指缩放改为手势期间只在 GPU 画布上预览、松手提交一次：自适应宽度下换算成字号（7–30sp），虚拟屏宽度下换算成列数（20–400），全屏 TUI 不会在手势过程中收到 SIGWINCH。`TerminalSearchTest` 覆盖按列命中、标点裁剪、搜索顺序与上限。


## 可选数据库工作台

`make server-database` 编译 `database` 原生模块。左侧“数据库”入口使用 Vue 原生连接树；选择数据库或表后，右侧会打开桌面数据库客户端式主工作区，提供顶部工具栏、数据库/表标签、对象页、数据/字段/索引/外键页和底部状态栏。连接 CRUD、Vault 密码、SSH 跳板、TLS、session、懒加载、表数据读写、CodeMirror SQL 控制台，以及表/字段/索引/外键结构修改都在原生界面完成。结构修改先生成 DDL、digest 和 revision 预览，再显式执行；MySQL 会报告部分成功，PostgreSQL 使用事务回滚。DBAdminer、iframe、主题桥接、旧路由和 `databaseadmin` 构建标签均已删除。完整接口、阶段和测试见[原生数据库工作台开发规范](database-workspace-development.md)。

数据库工作台默认不编入服务端。普通 `make server` 只包含未安装状态和面板入口，不链接 MySQL 或 PostgreSQL 驱动；需要时必须显式构建：

```bash
make server-database
```

产物为 `dist/server/velin-database-<os>-<arch>`。替换当前服务端二进制并重启后，左侧导航会出现“数据库”入口，也可以在代码编辑器顶栏直接打开“我的连接”。连接记录持久化在应用 SQLite 数据库中，支持保存多个 MySQL/MariaDB、PostgreSQL 连接；每条连接单独选择当前用户拥有的 SSH 跳板主机，并沿用该主机自身的直接连接或跳板链路。数据库名称可以留空，展开连接时原生界面会实时读取可访问数据库列表，点击具体数据库后再按当前库加载对象。

也可以直接安装到现有服务端路径：

```bash
make install-server-database INSTALL_BIN=/path/to/velin
```

数据库密码保存时使用现有 Vault 加密，列表和编辑接口只返回“是否已保存密码”；打开连接时才解密到进程内存。每个会话最长 2 小时，关闭面板、退出登录或锁定工作区会立即释放连接；同一用户最多同时打开 8 个会话。连接默认只读，可在每条连接中显式开启写入。原生 API 使用 `/api/databases/v1`；新旧数据库 API 都经过 Jeex Terminal 的登录、工作区锁定、CSRF 和同源检查。

可选组件测试：

```bash
make test-database
```

Go 是静态链接二进制，不支持在运行中的服务端热加载数据库驱动。因此“可选安装”通过独立构建目标实现，默认 Docker 镜像和普通服务端产物不会携带该组件。

容器部署需要显式启用：

```bash
docker build --build-arg VELIN_DATABASE=true -t jeex-terminal:database .
```


## 目录结构与编译/打包规范

为避免构建产物、临时调试文件和源码混放，项目统一采用以下目录标准：

- **业务源码（Git 跟踪，禁止放临时产物）**
  - `cmd/`、`internal/`：Go 服务端与 Agent 源码
  - `web/`：Vue 前端源码（构建产物位于 `web/dist/`，已忽略）
  - `mobile2/`：原生 Android 客户端（Gradle 构建缓存位于 `mobile2/**/build/`，已忽略）
  - `desktop/`、`*_windows*.go`、`wails.json`、`build/`：Wails Windows 桌面端源码及框架约定资源（注意：`build/` 存放 Windows 图标与 manifest，属于源码资产，不可删除）
  - `packaging/`：各平台打包配置与脚本（fnOS / Windows）
  - `assets/`：品牌图标等静态资源
- **统一打包产物目录：`dist/`（已加入 `.gitignore` 与 `.dockerignore`）**
  - `dist/server/`：Go 服务端二进制及 `.sha256`
  - `dist/android/`：Android Debug / Release APK 及 `.sha256`
  - `dist/windows/`：Windows 桌面端构建产物
  - `dist/fnos/`：飞牛 fnOS `.fpk` 安装包
- **统一临时调试目录：`.tmp/`（已加入 `.gitignore` 与 `.dockerignore`）**
  - 所有排查日志、验证截图、临时脚本统一放在 `.tmp/`，随时可用 `make clean-tmp` 一键清空，禁止再创建根目录 `artifacts/` 或 `.design/`。
- **运行期数据目录（绝对禁止清理或提交）**
  - `data/`：线上 SQLite 数据库与加密密钥
  - `.env`：线上环境配置
  - `clipboard/`：Web/移动端会话上传的图片与附件目录

### 统一构建入口（`Makefile`）

- `make server`：编译 Go 服务端输出到 `dist/server/`
- `make server-database`：编译原生数据库工作台与 MySQL/PostgreSQL 驱动
- `make install-server-database INSTALL_BIN=...`：构建并安装数据库管理启用版
- `make web`：构建前端静态资源到 `web/dist/`
- `make android` / `make android-release`：构建 Android APK 并同步输出与校验和到 `dist/android/`
- `make fnos`：构建 fnOS `.fpk` 到 `dist/fnos/`
- `make test`：运行后端 Go 测试与 Android 单元测试
- `make clean-tmp` / `make clean`：清理临时目录或全部打包产物（永不触碰 `data/` 与 `.env`）
