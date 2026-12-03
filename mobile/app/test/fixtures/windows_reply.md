能做。最省事的一条路，是把 Windows 的 OpenSSH Server 当作 SSH 主机接进来，新增一个「Windows 终端」主机类型只是预设和适配，不需要新协议。

我看了现在的代码，其实已经有一半底子了：

- [manager.go](/www/wwwroot/webssh.dev/internal/terminal/manager.go:1107) 的 `detectHostSystem` 会看 SSH banner，含 `windows` 就返回 `platform = "windows"`。
- [manager.go](/www/wwwroot/webssh.dev/internal/terminal/manager.go:835) 的 `connect()` 在 `platform == "windows"` 时直接 `sshSess.Shell()`，不套 `env VELIN_SESSION_ID=...`。
- [api.go](/www/wwwroot/webssh.dev/internal/api/api.go:1131) 只允许 `ssh / vnc / rdp` 三种协议，[HostDialog.vue](/www/wwwroot/webssh.dev/web/src/components/HostDialog.vue:478) 也只有这三个按钮，所以界面上没有入口。
- 真正的坑在 Linux 专属逻辑：`tmux` 是默认会话模式，Windows 上没有；`normalShellDirectory` 靠 `/proc/*/environ` 找 cwd，Windows 上必然失败（就是你之前遇到的「无法读取当前目录」）；`InitialDir` 用的是 `cd`；`ForegroundCommandLines`、AI 会话识别也全是 `/proc`。

几种接法对比：

| 方案 | 体验 | 成本 | 前提 |
|---|---|---|---|
| **Windows OpenSSH Server（推荐）** | 真 TTY，ConPTY 转发，xterm 的 ANSI/VT 正常；SFTP、编辑器、Git 全部复用现有链路 | 小，2～3 天 | Win10 1809+ / Server 2019+，能开可选功能 |
| 自建轻量 Agent（ConPTY + WebSocket） | 最好：不依赖系统 OpenSSH，可持久化会话、多路复用、文件 API 自己实现 | 大，1～2 周 | 能在目标机装服务/守护进程 |
| WinRM / PowerShell Remoting | 差：每次命令一个通道，没有持续 TTY，vim/top/codex 这类交互程序不能用 | 中偏大：WSMan SOAP、Negotiate/Kerberos/CredSSP 都要自己处理 | 5985/5986 可达 |
| WSL/Cygwin 里跑 sshd | 拿到的是 Linux shell，不是 Windows 终端 | 小 | 机器上已装 WSL |
| RDP RemoteApp | 不是终端 | — | — |

按方案 A 落地，改动大概是这些：

1. 主机表复用现有 `platform` 字段，加一个 `default_shell`（`powershell` / `pwsh` / `cmd` / `wsl`），保存时校验。
2. `connect()` 的 Windows 分支按 `default_shell` 起进程：`powershell.exe -NoLogo` 或 `cmd.exe /K chcp 65001`，初始目录用 `Set-Location 'C:\path'` / `cd /d`，并跳过 tmux 版本检查。
3. cwd 换成 Windows 可用的方式：启动时用 `-NoExit -Command "$env:VELIN_SESSION_ID='...'"` 打标记，再在 PowerShell 的 `prompt` 里输出 OSC 7（`ESC ] 7 ; file:///C:/path BEL`），前端解析后就能更新目录；拿不到时退回「手动输入路径」。
4. `BridgeDirectory`、`ForegroundCommandLines`、AI 会话扫描在 Windows 上直接返回 unsupported，避免每次都跑一遍 Linux 命令超时。
5. SFTP 路径归一化：盘符形式（`C:/Users/...`，Win32-OpenSSH 常见返回 `/C:/...`）要和 POSIX 路径分开处理，目录树根节点列驱动器。
6. 前端 `HostDialog` 加第四个按钮「Windows 终端」，选中后自动：`protocol=ssh`、`sessionMode=normal`、端口 22、隐藏 tmux 选项、显示一段「在目标机启用 OpenSSH」的提示。
7. 会话语义：`session_mode=normal` 断开即结束，Windows 主机默认就是这种；想要「关掉浏览器还继续跑」再上方案 B 的 Agent。

Windows 那边的准备步骤（管理员 PowerShell）：

```powershell
Add-WindowsCapability -Online -Name OpenSSH.Server~~~~0.0.1.0
Start-Service sshd
Set-Service sshd -StartupType Automatic
New-NetFirewallRule -Name sshd -DisplayName 'OpenSSH Server (sshd)' `
  -Enabled True -Direction Inbound -Protocol TCP -Action Allow -LocalPort 22
# 默认 shell 改成 PowerShell（不改就是 cmd.exe）
New-ItemProperty -Path 'HKLM:\SOFTWARE\OpenSSH' -Name DefaultShell `
  -Value 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe' -PropertyType String -Force
```

顺带两点：UTF-8 要在会话里 `chcp 65001` 并设 `[Console]::OutputEncoding`，否则中文会乱码；认证建议用密钥并把登录用户限制在指定组，Windows 的 sshd 对管理员组有单独的 `administrators_authorized_keys` 规则。

如果目标机不允许开 OpenSSH（比如只有 WinRM 或者干脆没有服务），那就得走方案 B 的 Agent；我可以先按方案 A 把「Windows 终端」主机类型做出来，跑通 SSH 直连、路径、cwd 和表单这几块。
