# 服务端 AI 异步投递队列

Android 的“加入队列”由服务端持久化、监测和投递。手机离开 AI 页、锁屏或离线后，已提交的任务继续执行。正常即时输入仍使用原有发送接口。

## 接口

接口均需要登录及会话所有权，写操作沿用 CSRF 校验。

- `GET /api/sessions/{id}/ai-queue`：当前队列、修订号及最近的任务结果。
- `POST /api/sessions/{id}/ai-queue`：`{task,paused}`。任务 UUID 是持久幂等键，同一个 ID 不会重复入队；不同内容复用 ID 返回冲突。
- `POST .../ai-queue/control`：`{action,revision}`；action 为 `pause`、`resume`、`clear`。
- `PATCH .../ai-queue/{taskID}`：`{action,text,revision}`；action 为 `edit`、`first`、`send`。`send` 是调到队首并恢复队列，仍需经过服务端状态检查。
- `DELETE .../ai-queue/{taskID}`：`{revision}`。取消待处理记录，不能撤回已写入的提示词。

任务包含 `id,text,attachments,cli,directory,record,status,error,createdAt,updatedAt`。附件沿用项目 `clipboard/clipboard-*` 上传路径。状态为 queued、dispatching、sent、failed、unknown、canceled。

## 可靠性

- SQLite 保存队列及所有任务幂等记录；返回最近 60 条任务，其中待处理任务优先。每会话最多 10 条待处理任务，每用户最多 100 条。
- 后台最多并行检查 4 个队列，同一队列串行投递。API 获得 HTTP 监听后才启动 worker；不会由争抢端口失败的进程提前投递。
- CLI 空闲需稳定至少 1.2 秒；running、awaiting_input、终端断开和无法确认会话记录时等待。CLI、目录或记录改变时暂停。
- 投递前验证附件存在，重新核对终端前台、屏幕及期间是否有人输入；检查与输入写入共用终端输入锁。
- 已写入任务后等待 CLI 开始执行或记录改变，避免历史记录尚未更新时连续写入下一条。45 秒未确认进入 CLI 会暂停，等待人工检查。
- 写入中断、超时、部分写入，或进程在写入后落库前退出，可能无法确定是否已发送。标记 unknown 并暂停，不会自动重发。用户核对终端后删除该记录，再恢复后续任务。
- 中断 AI 的接口会先暂停队列。暂停不能撤回已经进入写入阶段的任务。
- 服务重启后保留 queued 任务；dispatching 转为 unknown 并暂停。终端连接必须仍存在或被恢复，队列不会代替用户启动新的 AI CLI。

PTY 写入没有事务提交协议，因此不能承诺严格 exactly-once；实现选择不自动重发不确定结果，优先避免重复执行。

## Android

- 页面仅提交、同步和管理队列，不再根据前台活跃状态自动调用 aiSend 投递。
- 未确认提交的任务保存在按服务器、账号和会话隔离的本地 outbox；重试使用原 UUID。提交成功后才从 outbox 移除。
- 旧本地任务先持久化到 outbox 再迁移，迁移到服务端后保持暂停，用户确认后继续。
- 明确被服务端拒绝的本地任务可修改或删除；提交结果不确定的任务先联网同步后再操作。旧服务端不支持队列时保留本机内容并提示升级，不回退为手机自动投递。
- App 页面使用轮询同步队列，服务端投递不依赖该轮询或手机 WebSocket。

## 验证

`go test -race ./internal/api ./internal/store ./internal/terminal -run 'TestAI(Prompt|Queue)|TestQueuedAI'`

`make test-android`

覆盖数据库重开恢复、并发抢占、幂等重试、旧任务迁移、权限隔离、CSRF、忙碌和确认阻塞、投递结果不确定、终端输入变化以及无客户端时后台投递。
