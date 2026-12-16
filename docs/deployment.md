# 安装与配置

[返回首页](../README.md)

产品与代码标识统一为 **Jeex Terminal**。仓库、Go module、Docker 镜像、容器服务、可执行文件、安装目录、配置变量和发布文件名均使用 `jeex-terminal` 命名。

已有部署升级时，安装脚本会把旧 `.env` 前缀迁移到 `JEEX_*`，服务端仍可读取旧环境变量、旧数据库文件、旧备份、旧安装目录和旧登录 Cookie。首次切换完成后可重新登录，旧配置无需手工改名。

## 快速安装

需要 Linux、Docker Engine 和 Docker Compose v2：

```bash
curl -fsSL https://raw.githubusercontent.com/ttyob/jeex-terminal/main/install.sh | sh
```

当前用户没有 Docker 权限时：

```bash
curl -fsSL https://raw.githubusercontent.com/ttyob/jeex-terminal/main/install.sh | sudo sh
```

安装脚本会拉取 `ghcr.io/ttyob/jeex-terminal:latest`，创建数据目录和随机管理员密码。完成后会输出访问地址、管理员账号、密码和安装目录。

纯 HTTP 内网部署时，在首次安装命令中传入 Cookie 设置：

```bash
curl -fsSL https://raw.githubusercontent.com/ttyob/jeex-terminal/main/install.sh | JEEX_COOKIE_SECURE=false sh
```

已安装的实例可在安装目录的 `.env` 中修改 `JEEX_COOKIE_SECURE`，然后执行 `docker compose up -d`。

默认端口为 `8377`，默认安装目录为：

- root 用户：`/opt/jeex-terminal`
- 普通用户：`~/.local/share/jeex-terminal`

管理员可在「设置 → 版本更新」中直接升级。更新服务会拉取目标版本、重启主服务并执行健康检查，失败时自动恢复旧镜像和配置；主服务不挂载 Docker Socket。

从不含更新服务的旧版本首次升级时，先执行一次下面的命令更新 Compose 配置。之后可以直接使用网页中的一键更新：

```bash
/opt/jeex-terminal/update.sh
```

## Docker Compose

```bash
git clone https://github.com/ttyob/jeex-terminal.git
cd jeex-terminal
cp .env.example .env
docker compose build
docker compose run --rm --no-deps --user root --entrypoint sh jeex-terminal \
  -c 'chown -R jeex:jeex /app/data && chmod 700 /app/data'
docker compose up -d
```

启动前请修改 `.env` 中的 `JEEX_ADMIN_PASSWORD`；纯 HTTP 内网访问还需设置 `JEEX_COOKIE_SECURE=false`。数据保存在项目的 `data/` 目录中。

常用命令：

```bash
docker compose ps
docker compose logs -f jeex-terminal
docker compose restart jeex-terminal
docker compose down
```

忘记管理员密码时，可保留现有数据并重置密码。命令会撤销该管理员的旧登录会话，输出临时密码，并要求登录后修改：

```bash
docker compose run --rm --no-deps jeex-terminal --reset-admin-password
```

若要指定新密码和管理员用户名：

```bash
docker compose run --rm --no-deps \
  -e JEEX_ADMIN_USER=admin \
  -e JEEX_ADMIN_PASSWORD='替换为新密码' \
  jeex-terminal --reset-admin-password
```

使用安装脚本部署在 `/opt/jeex-terminal` 时，先进入该目录再执行上述命令。仅修改 `.env` 中的 `JEEX_ADMIN_PASSWORD` 不会重置已有账户。

## 下载发行版

服务端 Releases（`v*` 标签）提供 Windows 单 EXE 及校验文件，不再附带飞牛 `.fpk` 与 Android APK：

- `jeex-terminal-windows-gui-amd64-v<版本号>.exe`
- `checksums.txt`

Android 客户端在独立的 `android-v*` 标签发布，可在 [Releases 的 Android 版本](https://github.com/ttyob/jeex-terminal/releases?q=android-v)下载 `jeex-terminal-<版本号>-release.apk`、`.sha256` 与 `checksums.txt`。

标签命名、签名密钥与发布后校验见[发布流程](release.md)。

Docker 镜像发布到 `ghcr.io/ttyob/jeex-terminal`，支持 `linux/amd64` 和 `linux/arm64`。推送 `v*` 版本标签后，工作流会完成测试、Docker 镜像推送和 Windows 单 EXE 构建，再统一发布 GitHub Release。发布说明提供对应版本的 Docker 镜像地址；`latest` 跟随版本标签，`main` 分支构建发布为 `edge`。

## 飞牛 fnOS 原生应用包

仓库提供不依赖 Docker 的飞牛 fnOS `.fpk` 原生应用包，但该包已不再随版本自动发布，需要时按下面的命令自行构建。包内直接运行 Jeex Terminal Go 服务和 guacd，数据保存到 fnOS 应用数据目录，不影响现有 Compose 部署。升级请在飞牛应用中心安装新 `.fpk`，由应用中心执行停服、替换和启动流程：

```bash
packaging/fnos/build.sh
```

构建脚本默认构建当前主机架构，也可以显式指定架构：

```bash
JEEX_FNOS_VERSION=0.3.64 JEEX_FNOS_ARCH=amd64 packaging/fnos/build.sh
JEEX_FNOS_VERSION=0.3.64 JEEX_FNOS_ARCH=arm64 packaging/fnos/build.sh
```

忘记 fnOS 原生应用的管理员密码时，通过 SSH 登录 NAS 后执行：

```bash
sudo -u jeex env \
  TRIM_APPDEST=/var/apps/jeex-terminal/target \
  TRIM_PKGVAR=/var/apps/jeex-terminal/var \
  /var/apps/jeex-terminal/target/cmd/main reset-admin-password
```

命令会短暂停止 Jeex Terminal、生成并输出临时密码，然后恢复原有运行状态。指定新密码时增加 `JEEX_RESET_PASSWORD='替换为新密码'`；数据、主机和凭据不会被删除。

卸载 fnOS 原生应用时可选择保留或删除应用数据，默认保留以便重新安装。选择删除会永久清除数据库、主密钥、凭据、备份和日志。

将生成的 `dist/fnos/jeex-terminal-fnos-native-*.fpk` 在飞牛应用中心手动安装。首次安装向导会设置管理员账号和密码。构建脚本需要 Docker 和 GitHub 网络来提取对应架构的 guacd 运行库；安装后的 NAS 不需要 Docker。

## Windows 客户端

从 [Releases](https://github.com/ttyob/jeex-terminal/releases/latest) 下载 `windows-gui` EXE，放在当前用户可写的目录中双击运行。网页已内嵌，运行需要 WebView2 Runtime。管理员可在「设置 → 版本更新」中一键更新；程序会校验 Release 校验文件，短暂关闭并重启服务。若新版本未能启动，会恢复旧 EXE。首次升级到含更新器的版本需要手动下载安装；之后可在应用内更新。安装目录不可写时，请先将 EXE 移到用户目录后再更新。

启动时选择本次运行方式：

| 模式 | 使用方式 | 默认监听地址 |
| --- | --- | --- |
| 窗口模式 | 在客户端中打开完整工作台 | `127.0.0.1`，自动选择空闲端口 |
| 服务模式 | 保留服务管理小窗口，浏览器打开工作台 | `0.0.0.0:8377` |

服务管理窗口提供运行状态、访问地址、启动 / 停止 / 重启、开机自启、初始密码查看与复制、管理员密码修改和最小化。首次修改密码后不再显示旧初始密码；管理窗口修改密码会使该管理员的所有登录会话失效，密码长度遵循已有安全策略。

本机浏览器默认访问 `http://127.0.0.1:8377`，其他设备使用 `http://<Windows 内网 IP>:8377`，Windows 防火墙需允许该端口。服务模式端口被占用时显示错误，由用户处理后重新启动；窗口模式可自动切换空闲端口。在 EXE 同目录的 `.env` 中设置 `JEEX_ADDR` 可覆盖两种模式的默认监听地址。

最小化管理窗口后服务继续运行。关闭运行中的服务窗口时，可以选择最小化或停止并退出。开机自启使用当前 Windows 用户的启动项，登录 Windows 后自动进入服务模式并最小化；可在管理窗口关闭，不需要管理员权限。

两种模式共用 EXE 同目录的数据，数据库、主密钥和 `jeex-terminal.log` 都应在升级时保留。Jeex Terminal 专用 SSH 私钥保存在 `JEEX_DATA_DIR/ssh/jeex_ed25519`，默认位置为 EXE 同目录的 `data/ssh/jeex_ed25519`，升级时也要保留。初始凭据写入 `initial-admin-credentials.txt`，首次登录修改密码后会删除该文件。`JEEX_DATA_DIR` 可指定其他数据目录，`JEEX_WEB_DIST` 可切换为外部网页资源。RDP 网页连接需要配置可访问的 guacd，见 `JEEX_GUACD_ADDR`。

可以在 PowerShell 中直接指定模式（文件名替换为下载的版本）：

```powershell
.\jeex-terminal.exe --window
.\jeex-terminal.exe --service
.\jeex-terminal.exe --service --minimized
```

遗失密码时，可从服务管理窗口设置新密码，也可先退出客户端再执行以下命令，在窗口模式中查看重置后的临时凭据：

```powershell
.\jeex-terminal.exe --reset-admin-password
```

## 配置

Jeex Terminal 默认读取运行目录中的 `.env`，同名系统环境变量优先。

管理员可在「设置 → AI 模型」配置 Agent 专用代理，支持 HTTP、HTTPS、SOCKS5（例如 `http://127.0.0.1:7890`），留空时直连。代理仅用于 AI Agent 的模型列表、对话和连接测试，保存后立即生效；包含账号密码的代理地址会加密保存。Docker 部署时填写容器能够访问的代理地址。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `JEEX_ADDR` | `0.0.0.0:8377` | Web 服务监听地址 |
| `JEEX_ADMIN_USER` | `admin` | 首次启动创建的管理员账号 |
| `JEEX_ADMIN_PASSWORD` | 空 | 首次启动管理员密码 |
| `JEEX_DATA_DIR` | `data` | 数据库、主密钥及备份的存储目录 |
| `JEEX_COOKIE_SECURE` | `true` | 会话 Cookie 仅通过 HTTPS 发送；纯 HTTP 内网部署必须显式设置为 `false` |
| `JEEX_EMBED_ORIGINS` | 空 | 允许嵌入 Jeex Terminal 的可信来源，多个来源用逗号分隔，例如 `https://nas.example.com`；`*` 允许任意来源，仅供飞牛原生应用壳层使用 |
| `JEEX_TRUSTED_PROXY_CIDRS` | 空 | 可信反向代理网段，只有来自这些网段的请求才会读取 `X-Real-IP` |
| `JEEX_HOST_PORT_ADDR` | `127.0.0.1` | 主机端口代理监听地址 |
| `JEEX_GUACD_ADDR` | `127.0.0.1:4822` | RDP 使用的 guacd 地址 |
| `JEEX_DESKTOP_PROXY_ADDR` | `127.0.0.1` | RDP 跳板代理监听地址 |
| `JEEX_RDP_DRIVE_DIR` | `/tmp/jeex-rdp-drives` | RDP 磁盘映射目录；使用外部 guacd 时需与 guacd 共享此路径 |
| `JEEX_RDP_RESIZE_METHOD` | `display-update` | RDP 分辨率调整方式；FPK 默认使用无需动态插件和二次连接的 `none` |
| `JEEX_RDP_DISABLE_GFX` | `false` | 禁用 RDP GFX 图形管线；FPK 默认禁用以兼容原生运行目录 |
| `JEEX_AI_BASE_URL` | 空 | OpenAI 兼容 API 地址 |
| `JEEX_AI_MODEL` | 空 | AI Agent 模型名称 |
| `JEEX_AI_API_KEY` | 空 | AI API Key |

公网部署请使用 Caddy、Nginx 等反向代理提供 HTTPS；同时通过防火墙限制外部直接访问 `8377` 端口。飞牛原生应用包默认设置 `JEEX_EMBED_ORIGINS=*` 以兼容应用中心弹窗；安装向导填写明确来源后只放行这些来源。Docker 和普通安装默认禁止嵌入，配置内嵌页面时应填写明确来源，不要把 `*` 用于公网入口。反向代理必须覆盖而不是追加 `X-Real-IP`，并将代理网段写入 `JEEX_TRUSTED_PROXY_CIDRS`。guacd 没有认证能力，Compose 已将其限制在 `127.0.0.1:4822`，不要将该端口暴露到公网。Compose 会自动为 Jeex Terminal 和 guacd 共享 RDP 磁盘映射目录。

### 内嵌 Tailscale

管理员可在「设置 → 组网」中配置节点名称、控制面地址和 Auth Key，并通过服务状态开关启停。默认关闭；只有开启并保存后，Jeex Terminal 才会在当前进程中启动 `tsnet` 用户态网络。节点身份保存在 `data/tailscale`，升级和重启时必须保留。

启用后，在 Jeex Terminal 主机列表中直接填写 Tailnet IP 或 MagicDNS 名称；SSH、SFTP、RDP、Web 代理和端口转发的远端出站连接都会通过内嵌节点。Jeex Terminal 不安装 `tailscaled`、不创建系统 TUN，也不要求容器增加 `NET_ADMIN`。Auth Key 只保存在服务端加密数据中。

启用后服务端还会把同一 HTTP Handler 监听在 Tailnet 的 `:8377`，无需公网 IP、端口映射或 Funnel。状态接口返回 `http://100.x.y.z:8377` 形式的 Android 服务器地址；Tailnet ACL 可只允许指定手机访问该端口。Tailnet 明文 HTTP 只存在于 WireGuard 加密隧道内，登录 Cookie 在该内部监听上按非 Secure Cookie 处理；宿主公网 HTTPS 入口仍维持原 Cookie 策略。

Tailnet 入口使用当前 `JEEX_ADDR` 的端口；无效配置回退到 8377。关闭 Tailscale 或修改节点配置时，旧 `tsnet` 监听会被关闭并在新节点上重建。

### Android 内嵌 Tailnet

Android 在「设置 → 服务器管理」的添加/编辑服务器弹窗中配置内嵌节点，登录页保留首次连接前的快捷配置。Tailnet 名称、控制面和 Auth Key 属于对应的服务器配置，可保存多个服务器各自的 Tailnet 或 Headscale 网络；同一时间只连接当前服务器所属的一个网络，切换服务器时自动停止旧节点并连接新网络。需要交互授权时，服务器管理页会显示当前网络状态和授权入口。客户端通过 gomobile 构建的 `tsnetbridge` 在独立前台服务中运行用户态 Tailscale 节点，再启动仅监听 `127.0.0.1` 的 HTTP CONNECT 代理。OkHttp 的 HTTP、WebSocket、AI 任务连接仅在当前目标域名匹配服务器地址时使用该代理，不需要 `VpnService`，不会接管其他 App 或其他服务器流量。

服务端 Tailnet 进入 `Running` 后，「组网」设置页会提供“扫码添加安卓设备”。二维码优先使用 `<hostname>.<MagicDNS 后缀>:<入口端口>`，安卓客户端扫码后自动创建服务器并启用 Tailnet。二维码不携带 Jeex 登录密码或 Tailscale Auth Key；首次加入仍需在手机完成一次 Tailscale 授权。服务器应保持 `data/tailscale`，手机应保持应用数据，以保留节点身份和稳定地址；日常连接优先使用 MagicDNS，不要长期写死 `100.x` 地址。

本地代理使用每次启动随机生成的能力令牌，代理本身也要求 Proxy-Authorization；令牌只经应用加密偏好和同 UID 的 AI 监控服务同步，避免同机其他 App 扫描 loopback 端口后借用 Tailnet。

节点名称、控制面和 Auth Key 随服务器资料保存在 Android 加密偏好；每个控制面/节点名称组合使用独立状态目录，节点身份保存在应用私有目录。支持官方 Tailscale 控制面与 Headscale，也支持无 Auth Key 时打开交互登录授权链接。服务会接收 `ConnectivityManager` 的默认网络、接口地址和 MTU 变化并注入 `tsnet`，网络切换后主动唤醒 Tailscale 网络监视器。

Android 原生桥在启动 `tsnet` 前创建 `<节点状态目录>/logs`，并通过 `TS_LOGS_DIR` 指定 Tailscale 后端日志目录。仅设置 `tsnet.Server.Dir` 不足以覆盖 Android socket-statistics 日志初始化；缺少此配置时，Android 无可写的系统日志目录和 `/tmp` 回退，会触发 Go panic 并终止整个客户端进程，Java/Kotlin 的异常捕获无法拦截。此修复只涉及客户端，覆盖安装即可保留现有服务器配置和节点身份。

冷启动恢复已启用 Tailnet 的服务器时，客户端会先显示完整连接遮罩，依次完成节点初始化、私网连接和 `/api/health/ready` 验证，再恢复首页及上次打开的页面，避免网络未恢复时显示会话或终端错误。普通连接等待最多 45 秒，需交互授权时另提供 180 秒等待窗口，服务器验证请求最多 12 秒。失败后可重新连接；加载期间及失败后均可切换其他已保存服务器，切换会取消旧的验证请求并保留原服务器配置。应用回到前台不会重复初始化已连接的节点。

服务端「设置 → 组网」会读取当前 Tailnet 的 peer 状态并展示成员总数、在线数、直连数和转接数。成员行包含节点名称、系统、Tailnet IP、用户、当前路径和最后握手时间；路径优先按 WireGuard 直连地址判定，其次识别节点中转、DERP 区域中转、空闲、建链中和离线。该列表仅管理员可见，页面停留在组网设置时每 5 秒刷新。

Android 客户端会把服务器地址中的 MagicDNS 域名或 Tailnet IP 与 peer 列表匹配。匹配成功后，主界面连接状态条和 Tailscale 常驻通知会显示目标节点当前的直连、DERP/节点中转或等待状态。状态来自本机 `tsnet` 的实际 `Status`，不根据公网连接或服务器可达性猜测。

Android AAR 由 `mobile2/tailscalebridge/build-aar.sh` 使用 Go、gomobile 和 Android NDK 构建，Gradle `:app:buildTailscaleBridge` 会生成 ARM64 ABI 产物。应用和终端原生库也只保留 ARM64，因此不会再生成 32 位 ARM、x86 或 x86_64 安装包。

0.4.18 Release 仍是包含四种 ABI 的历史统一 APK；从 0.4.19 起只发布 ARM64 APK。0.4.20 和 0.4.21 曾使用原生库安装时解压以缩小下载包；为降低部分旧版 Android/OEM 系统上的原生库加载与验证兼容问题，后续构建恢复未压缩直加载，APK 约 26 MiB。内嵌 Tailscale/WireGuard/Go 运行时仍是包体最大的部分。

## 数据与备份

`data/` 目录包含：

- `jeex.db`：用户、主机、会话和设置
- `master.key`：SSH 敏感数据的加密主密钥

管理员可以在设置中创建密钥加密备份。备份包含数据库和 `master.key`，不包含 `.env`。恢复时必须使用创建备份时输入的同一密钥。

## 常见问题

- `ssh: unable to authenticate`：检查用户名、密码、私钥和远端 SSH 认证策略。
- `tmux session not found`：远端会话已经不存在；也可以把主机会话模式改为普通 SSH。
- 无法启动：检查端口占用、数据目录权限以及 `docker compose logs -f jeex-terminal`。
- Windows GUI 异常：查看 `jeex-terminal.exe` 同目录下的 `jeex-terminal.log`。

发布版本与校验文件见 [GitHub Releases](https://github.com/ttyob/jeex-terminal/releases)。
