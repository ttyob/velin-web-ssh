# 本地终端

管理员可在 Web 的“新建终端”或 Android 会话页的“新建会话”中选择“本地终端”。无需添加 SSH 主机、凭据或开启本机 SSH 服务。

“本地”始终是运行 Jeex 服务端或 Windows 桌面版的机器，不是浏览器或手机所在设备。入口显示系统和 Shell；Docker/Podman 部署时明确显示容器内，不能借此进入宿主机。

- Windows：优先 PowerShell 7（pwsh），然后 Windows PowerShell，最后 cmd。使用 ConPTY，需要 Windows 10 1809 / Server 2019 或更新系统。启动子进程时必须设置 `STARTF_USESTDHANDLES` 并让 stdin/stdout/stderr 保持 `NULL`；否则 Wails GUI 或无控制台服务进程中被重定向的父标准句柄会复制给 PowerShell，导致进程已启动但输出绕过 ConPTY，网页终端只剩光标。
- Linux：优先使用有效的 SHELL 环境变量，然后 bash、sh；使用本机 PTY。初始目录为运行账号的主目录。
- Shell 以 Jeex 进程的系统账号运行。只有管理员可以查询本地环境、创建或连接本地终端；本地终端不开放公开分享。
- 支持多会话、终端输入输出、尺寸调整以及浏览器断线后的重新连接。关闭终端会结束对应进程；Jeex 重启后需重新创建，不会悄悄重放命令。
- 当前入口提供终端能力。本地文件传输、SSH 主机监控与本地 AI 会话发现尚未接入；依赖 SSH 的文件入口禁用，不伪装成远程 SSH 主机。

接口：GET /api/local-terminal 查询执行环境；POST /api/local-terminal（可选 name）创建会话。后续复用已有的 /api/sessions 和终端 WebSocket 通道。Shell 和运行账号由执行端决定，客户端不能传入任意可执行文件或切换系统账号。
