# Jeex Terminal（新客户端）需求与实现范围

包名 `app.jeex.terminal`，与旧版 `io.velin.velin_mobile` 并存，可同时安装。

## 目标

用原生 Android 重写一个"只做四件事"的移动端：登录、会话、终端、AI 对话、文件（SFTP）。
完全复用现有 Jeex 服务端的 `/api` 与 `/ws` 契约，服务端保持增量演进，不推翻现有接口。

## 技术选型

| 项 | 选择 | 原因 |
| --- | --- | --- |
| 语言 / UI | Kotlin + Jetpack Compose + Material 3 | 默认组件，排版一致，维护成本低 |
| 终端渲染 | 内嵌 Termux 的 terminal-emulator / terminal-view | 成熟的 VT 解析、滚动缓冲、文本选择，避免自研 |
| 网络 | OkHttp（HTTP + WebSocket 共用 CookieJar） | 与网页端一致的会话鉴权 |
| 持久化 | EncryptedSharedPreferences | Cookie、CSRF、设备 ID |
| 最低版本 | Android 8.0（API 26）/ target 35 | 覆盖面与系统行为平衡 |

## 信息架构

三屏，没有底部 Tab：

1. 登录页：服务器地址、用户名、密码、TOTP。
2. 会话列表（首页）：会话卡片、状态、创建/重命名/终止、抽屉里的主机与设置、退出登录。
3. 会话页：全屏终端 + 顶栏「对话」按钮，AI 以底部弹层形式打开；每个主机另有文件页。

不再有"AI 绑定会话"的概念：AI 视图永远跟随当前打开的终端会话，服务端按前台进程检测 CLI。

## 终端

- WebSocket：`/ws/sessions/{id}?attach=view&device=<uuid>`，断线按 0.8s→6s 退避重连，并用 `stream`/`offset` 续传。
- 输入：base64 + `inputID`（幂等回执），`not_controller` 时自动请求控制；只读时顶部提示"点击接管"。
- 尺寸：`resize` 防抖 280ms，捏合缩放调字号后自动重新计算行列。
- 中文输入：`shouldEnforceCharBasedInput = true`，走 IME 的 commitText，不再依赖按键映射。
- 手势：单指滑动滚动历史、双指缩放字号、长按选择文本、单击唤出键盘。

## AI 对话

- `GET /api/sessions/{id}/ai-conversation` 判断可用性与标签；不可用时展示服务端给出的原因。
- `GET .../stream` 轮询（执行中 1.4s，空闲 2.5s），用 `since` 做签名比对，`replace`/`after` 决定整体替换或追加。
- `POST .../input` 发送，`POST .../interrupt` 中断；执行中显示状态徽标。
- 消息按手机宽度重排：用户消息右对齐气泡，AI 消息整宽渲染，支持 **粗体** 与 `行内代码`。

## 文件

- SFTP 列目录、进入/返回、新建目录、重命名、删除（二次确认）、上传、下载（系统文件选择器）。
- 复用活跃 SSH 会话（`?session=`），没有存储凭据的密钥主机也能浏览。

## 明确不做

Git、代码编辑器、Docker、Telegram、VNC、Web 服务管理、旧客户端的功能平移。
这些留在网页端，移动端保持"三个动作就能用"。

## 服务端

现有接口已覆盖全部需求，本次没有新增 API，也不需要重新部署服务端。

## 构建与分发

```bash
cd mobile2
JAVA_HOME=/opt/jeex-terminal-mobile/java ANDROID_HOME=/opt/jeex-terminal-mobile/android-sdk \
  ./gradlew :app:assembleRelease --no-daemon
```

签名读取 `/root/jeex-terminal-release/key.properties`，产物复制到 `artifacts/android/jeex-terminal-next-<版本>-<code>.apk`，
同目录写 `.sha256`，内网下载 `http://192.168.0.111:8388/<文件名>.apk`。

## 已知限制

- AI 会话只解析 Codex 与 Claude Code 的 resume 记录，其它 CLI 返回不可用原因。
- 断线重连依赖服务端环形缓冲，超出缓冲范围的历史需要重新打开会话。
- 未做离线缓存：每次进入会话都重新握手，保证状态与服务器一致。
