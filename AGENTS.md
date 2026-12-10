# Jeex Terminal (`velin-web-ssh`) 仓库协作与构建规范

## 目录标准
- **核心源码（禁止存放临时文件或构建产物）**
  - `cmd/`、`internal/`：Go 服务端与 Agent 源码
  - `web/`：Vue 前端源码（构建输出至 `web/dist/`）
  - `mobile2/`：原生 Android Jetpack Compose 客户端
  - `desktop/`、`*_windows*.go`、`wails.json`、`build/`：Wails Windows 桌面端（`build/` 为 Wails 图标与 manifest 源码目录，**禁止删除**）
  - `packaging/`：fnOS `.fpk` 与 Windows 打包配置
  - `assets/`：静态品牌资源
- **唯一打包产物目录：`dist/`**（已 `.gitignore` / `.dockerignore`）
  - `dist/server/`：Go 服务端二进制及 `.sha256`
  - `dist/android/`：Android Debug / Release APK 及 `.sha256`
  - `dist/windows/`：Windows 桌面端产物
  - `dist/fnos/`：飞牛 `.fpk` 安装包
- **唯一临时调试目录：`.tmp/`**（已 `.gitignore` / `.dockerignore`，禁止在根目录再建 `artifacts/` 或 `.design/`）
- **运行期数据目录（绝对禁止清理或提交）**
  - `data/`：线上 SQLite 数据库与加密密钥
  - `.env`：线上环境变量配置
  - `clipboard/`：项目会话上传的图片与附件目录

## 统一构建与测试入口（`Makefile`）
- `make server`：编译 Go 服务端到 `dist/server/`
- `make web`：构建前端到 `web/dist/`
- `make android` / `make android-release`：构建 Android APK 到 `dist/android/`
- `make fnos`：构建 fnOS `.fpk` 到 `dist/fnos/`
- `make test`：运行后端 Go 测试与 Android 单元测试
- `make clean-tmp` / `make clean`：清理 `.tmp/` / `dist/`（永不触碰 `data/` 与 `.env`）

## 关键约定
- 发布分两条线：服务端 `v*` 标签只发布 Docker 镜像与 Windows EXE；Android 用 `android-v*` 标签单独发布 APK。飞牛 `.fpk` 不再随版本发布，需要时执行 `packaging/fnos/build.sh` 本地构建。
- 移动端与 Web 端向会话上传的图片/附件必须保存到 `<当前项目目录>/clipboard/clipboard-<ts>-<name>`，禁止写入系统 `/tmp`。
- 远程执行辅助脚本或读取 SQLite（如 Codex 会话数据库）必须只读打开（`mode=ro`）并通过 `shellQuote` 安全传参，防止命令/SQL 注入。
