# 独立 AI 聊天

Web 工作区左侧「AI 聊天」打开左右栏大弹窗，也可以打开独立全屏页 `/ai`。复用设置中的 OpenAI 兼容模型配置，无需主机或 SSH，也不提供命令执行工具。识别图片需选择支持 Vision 的模型。

## 页面与会话

左栏提供新建、搜索、按时间分组的历史列表、重命名和删除，可以折叠为窄图标栏；手机端改为抽屉。右栏新会话的输入框居中，有消息后固定到底部，消息宽度与输入框对齐。

每个用户可保存多条会话。新建不会清空历史；第一次发送时才创建数据库记录，避免空会话堆积。首条提问自动作为名称，也可以手动重命名。每条会话分别保存消息、模型、推理强度、图片引用、思考内容和 token 数；编辑重发仅替换当前会话的该提问及后续消息。

历史内容存储在服务端 SQLite。旧的单会话记录首次升级时迁移为「历史对话」，迁移只执行一次，删除后的记录不会在重启后重新出现。旧 Android 单会话 API 兼容保留；Android 独立问答入口仍隐藏。

客户端分别记住会话草稿、图片、滚动位置和模型选择，切换会话不会取消其他会话的生成。草稿仅保存在当前页面内存中；刷新恢复服务端消息和本浏览器上次选择的会话。关闭整个页面或弹窗会取消该页面发起的生成。其他窗口的更新每四秒同步；版本检查防止并发覆盖，生成中的会话不可重命名或删除。

## 生成与图片

生成使用 POST + SSE，服务端每秒保存部分回复，断开时再保存一次。流式连接每十五秒发送心跳，单次生成最长十分钟。浏览器提供停止按钮、Markdown、代码高亮/复制、思考折叠、重新生成及编辑重发。

支持粘贴、拖放和选图，每条消息最多四张，每张最多 8 MB，支持 PNG、JPEG、GIF，上限两千万像素。图片保存到运行目录的 `clipboard/clipboard-<时间戳>-<唯一文件名>`，仅上传用户可通过认证接口读取。删除会话不会清理 `clipboard/`。Compose 挂载项目的 `clipboard/` 到 `/app/clipboard`，保留图片跨容器重建。

历史请求总大小限制 32 MB，单会话最多约一百轮，达到限制可新建另一条会话。

## 接口

所有接口使用现有登录、锁屏和 CSRF 校验。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/ai/chats` | 当前用户会话摘要、配置状态、默认模型 |
| POST | `/api/ai/chats` | 创建空会话 |
| GET | `/api/ai/chats/{id}` | 完整消息与生成状态 |
| PATCH | `/api/ai/chats/{id}` | 带 `revision`、`title` 重命名 |
| DELETE | `/api/ai/chats/{id}` | 带 `revision` 删除会话 |
| POST | `/api/ai/chats/{id}/stream` | 发送、重新生成、编辑重发 |
| POST | `/api/ai/chat/images` | multipart 字段 `image` 上传图片 |
| GET | `/api/ai/chat/images/{id}` | 当前用户图片 |

旧的 `/api/ai/chat` 与 `/api/ai/chat/stream` 兼容访问该用户的默认历史会话。

流式请求包含 `revision`、`content`、`imageIDs`、`model`、`reasoningEffort`，重新生成使用 `retry: true`，编辑使用 `editID`。服务端只使用对应用户、对应会话的历史构建上下文，不接受客户端提交的历史消息。

SSE 事件：`state` 为已保存的初始对话，`delta` 包含 `content`、`reasoning`、可选 `totalTokens`，`heartbeat` 保持连接，`error` 提供错误信息，`done` 返回最终保存的对话。生成失败也会尝试保存部分内容并发送 `done`，客户端会保留错误提示。

## 验证

- `go test ./internal/agent ./internal/api ./internal/store`：模型流、迁移、版本、用户和会话隔离、重试、编辑、重命名、删除及中断保存。
- `go test -race ./internal/api ./internal/store ./internal/agent -run 'QuickChat|GeneralChat'`：相关并发检查。
- `make web` 与 `make server`：类型检查、前后端构建。
- `npm --prefix web run test:quick-chat`：启动 `.tmp/` 内的隔离数据库和测试账号，使用真实 Go API、SQLite 和本机模拟模型测试完整操作、图片上传、后台生成、取消、折叠及手机布局。截图输出到 `.tmp/quick-chat-browser/`。需先构建前后端及安装 Playwright Chromium，可用 `CHROMIUM_PATH` 指定浏览器。该检查不访问线上账号或模型。

不同模型的多模态和推理参数兼容性仍需实际模型联调。
