<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-white.png">
  <img src="assets/brand/logo-black.png" width="100" alt="Jeex Terminal">
</picture>

# Jeex Terminal

**自托管的 SSH 与远程桌面工作区**

主机、终端、文件、代码与内网 Web，一个界面管理。

[![Build](https://github.com/ttyob/jeex-terminal/actions/workflows/container.yml/badge.svg)](https://github.com/ttyob/jeex-terminal/actions/workflows/container.yml)
[![Release](https://img.shields.io/github/v/release/ttyob/jeex-terminal?display_name=tag&sort=semver)](https://github.com/ttyob/jeex-terminal/releases/latest)
[![Docker](https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?logo=docker&logoColor=white)](https://github.com/ttyob/jeex-terminal/pkgs/container/jeex-terminal)

[快速安装](#快速安装) · [下载安装包](https://github.com/ttyob/jeex-terminal/releases/latest) · [使用文档](docs/deployment.md) · [开发指南](docs/development.md)

</div>

![Jeex Terminal 工作区：主机分组、多标签分屏终端与实时资源监控](.github/assets/jeex-workspace.png)

<p align="center"><sub>工作区 · 主机分组、多标签分屏 SSH 终端、实时资源监控</sub></p>

![Jeex Terminal SFTP：目录树、拖拽传输、断点续传与压缩解压进度](.github/assets/jeex-sftp.png)

<p align="center"><sub>SFTP · 目录树与拖拽传输、隐藏文件、压缩解压进度与取消</sub></p>

![Jeex Terminal 代码编辑器：语法高亮、文件树、Git 追溯与 AI 辅助](.github/assets/jeex-editor.png)

<p align="center"><sub>代码编辑器 · 语法高亮、文件树、单行 Git 追溯与 AI 辅助</sub></p>

## 功能

| 能力 | 说明 |
| --- | --- |
| **终端工作区** | 多标签、分屏、主题、搜索、命令面板与快速打开，tmux 断线后可恢复现场 |
| **主机管理** | 分组与标签、跳板机、OpenSSH 配置导入、资源监控、Docker 与容器管理 |
| **SFTP 文件管理** | 目录树与拖拽移动、右键属性、隐藏文件、分片上传队列（可停止、失败续传重试），tar.gz / tar.bz2 / tar.xz / tar / zip 压缩与解压（带进度、可全部取消），文件分享 |
| **代码编辑器** | 基于 CodeMirror 6，14 种以上语言高亮；大纲、问题与引用面板；项目级搜索替换、快速打开、格式化差异预览、文件快照历史、单行 Git 追溯、Markdown 双栏预览，以及 AI 代码分析与 AI 生成提交说明 |
| **Git 管理** | 分支总览、合并预览与冲突解决、把当前分支合并到指定目标分支（可勾选合并后推送）、拉取与推送、可取消的任务队列、提交详情与历史记录 |
| **远程桌面** | 网页 RDP / VNC，Windows 版可直接拉起本地 RDP |
| **内网访问** | Web 代理、端口转发、Tailscale 组网 |
| **会话与分享** | 终端会话与文件均可生成限时链接，支持密码保护与只读权限 |
| **运维扩展** | Telegram 会话进度、需求回复、状态通知与项目文件传输（按用户授权），可选 AI Agent 与专用代理 |
| **AI CLI 对话与托管** | 支持 Claude Code / Codex / Antigravity CLI 会话绑定与一键启动，实时流式对话、Markdown 渲染、思考过程拆分、工具调用展示、Token/费用统计、模型切换、终端审批交互，以及服务端任务中心与状态通知 |
| **原生 Android 客户端** | 基于 Kotlin + Jetpack Compose，支持原生 SSH 终端（CJK 字符与 tmux 滚动）、AI CLI 实时对话、SFTP 文件管理与代码编辑、内网 Web 代理浏览器、主机监控、应用锁与应用内更新 |
| **安全与备份** | TOTP 两步验证、PIN / 生物识别锁屏、主机指纹校验、加密备份，Docker / Windows / Android 支持应用内升级，fnOS 通过应用中心安装自建包 |

## 快速安装

Linux 需先安装 Docker Engine 和 Docker Compose v2：

```bash
curl -fsSL https://raw.githubusercontent.com/ttyob/jeex-terminal/main/install.sh | sh
```

安装完成后会显示访问地址和初始管理员账号、密码。默认端口 **8377**，首次登录需修改密码。

管理员可在「设置 → 版本更新」中检查并一键升级。Docker 安装版、Windows 桌面版与 Android 客户端均支持应用内更新；Windows 会校验下载文件并在启动失败时恢复旧程序。首次升级到包含更新器的 Windows 版本仍需手动下载安装。飞牛 fnOS 原生包不再随版本发布，需要时按 [fnOS 打包说明](packaging/fnos/README.md)自行构建，再通过应用中心安装。

也可以使用命令升级（默认 root 安装目录）：

```bash
/opt/jeex-terminal/update.sh
```

普通用户默认安装到 `~/.local/share/jeex-terminal`。HTTP 内网部署需设置 `JEEX_COOKIE_SECURE=false`；安装权限、Compose 部署与 HTTPS 配置见[安装文档](docs/deployment.md)。

## 选择版本

| 平台 | 获取方式 | 说明 |
| --- | --- | --- |
| **Docker Web** | [容器镜像](https://github.com/ttyob/jeex-terminal/pkgs/container/jeex-terminal) | `amd64` / `arm64`，浏览器访问 |
| **Windows** | [下载 `.exe`](https://github.com/ttyob/jeex-terminal/releases/latest) | 启动时选择窗口 / 服务模式，需要 WebView2 Runtime |
| **Android** | [下载 `.apk`](https://github.com/ttyob/jeex-terminal/releases?q=android-v) | 独立发布（`android-v*` 标签），原生客户端（Android 8.0+），支持终端、AI 对话、文件管理与内网 Web 代理，可在设置中检查更新 |

Docker 镜像：`ghcr.io/ttyob/jeex-terminal:latest`。固定版本可使用对应版本标签，开发构建使用 `edge`。

飞牛 fnOS 的 `.fpk` 已从自动发布中移除，需要时自行执行 `packaging/fnos/build.sh` 构建。

## 文档

- [更新日志 / 发布说明](CHANGELOG.md)：各版本核心变更与升级提示
- [安装与配置](docs/deployment.md)：Docker / fnOS / Windows、环境变量、密码重置与备份
- [开发与构建](docs/development.md)：本地开发、测试、打包与发布
 - [发布流程](docs/release.md)：标签约定、产物清单、签名密钥与发布后校验
- [Telegram 配置与使用](docs/telegram-bot-development.md)
- [fnOS 打包说明](packaging/fnos/README.md)
- [问题反馈](https://github.com/ttyob/jeex-terminal/issues)

升级时请保留数据目录，尤其是 `jeex.db` 和 `master.key`；Windows 版数据位于 EXE 所在目录。
