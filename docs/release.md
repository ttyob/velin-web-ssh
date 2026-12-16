# 发布流程

发布流程的唯一事实来源。开发文档只保留摘要，具体步骤、产物名与校验方式以本文为准。

## 发布通道

| 通道 | 触发方式 | 产物 | 应用内更新 |
| --- | --- | --- | --- |
| 服务端 | 推送 `v<版本>` 标签 | Docker 镜像（`amd64` / `arm64`）、Windows 单 EXE、`checksums.txt` | 设置 → 版本更新 |
| Android | 推送 `android-v<版本>` 标签，或手动运行工作流 | `jeex-terminal-<版本>-release.apk`、`.sha256`、`checksums.txt` | 设置 → 检查更新 |

两条线的版本号互不联动。自 2026-12-10 起服务端发布不再包含飞牛 `.fpk`，Android 也不再跟随服务端版本；fnOS 安装包需要时本地构建，手动分发。

## 版本号规则

- 服务端：`v<major>.<minor>.<patch>`，必须是三段纯数字，例如 `v0.3.87`。构建时通过 `JEEX_VERSION` 注入 `internal/version.Current`，一键更新依赖这个值判断能否升级。
- Android：同样是三段数字，`versionCode = major * 10000 + minor * 100 + patch`（`0.3.87` → `387`）。CI 用 `JEEX_VERSION_NAME` 注入；本地构建读 [build.gradle.kts](../mobile2/app/build.gradle.kts) 里的默认值，发版前先改这一行。
- Docker 标签由 `docker/metadata-action` 派生：`v0.3.87`、`0.3.87`、`0.3` 与 `latest` 指向同一镜像；`main` 分支构建发布为 `edge`。

## 发布前检查

```bash
go build ./...
go vet ./...
go test ./...
cd mobile2 && ANDROID_HOME=/opt/android-sdk ./gradlew :app:testDebugUnitTest --no-daemon
cd .. && git status -sb
```

- `git status` 只应出现本次要发布的改动；`data/`、`.env`、`clipboard/` 永远不提交。
- 在 [CHANGELOG.md](../CHANGELOG.md) 顶部补上本次版本段落：新增功能、优化与修复、下载与升级说明。
- `internal/terminal` 中依赖真实 tmux / PTY 的少数用例在没有 tmux 服务的机器上会失败，先确认是否属于本机环境问题。

## 服务端发布

```bash
git tag v0.3.87
git push origin v0.3.87
```

[container.yml](../.github/workflows/container.yml) 依次执行：

1. `test`：Go 测试、`go vet`、fnOS 配置校验、前端测试与构建、launcher 与 Telegram 回归。
2. `publish`：推送多架构镜像 `ghcr.io/ttyob/jeex-terminal`。
3. `windows-desktop`：Wails 构建窗口 / 服务双模式 EXE，并以内部工作进程做冒烟测试。
4. `release`（仅标签触发）：下载 EXE，生成只含 EXE 一行的 `checksums.txt`，创建 GitHub Release。

发布后的资产：

- `jeex-terminal-windows-gui-amd64-v0.3.87.exe`
- `checksums.txt`
- 镜像 `ghcr.io/ttyob/jeex-terminal:0.3.87`（同时带 `v0.3.87`、`0.3`、`latest`）

fnOS 不参与自动发布。需要时执行 `JEEX_FNOS_VERSION=0.3.87 packaging/fnos/build.sh`，产物在 `dist/fnos/`，通过飞牛应用中心手动安装。

## Android 发布

先确认 `mobile2/app/build.gradle.kts` 的默认版本已更新，然后打标签：

```bash
git tag android-v0.3.87
git push origin android-v0.3.87
```

也可以手动运行 `Build and publish Android client` 工作流，在 `version` 输入里填写 `0.3.87`。

[android.yml](../.github/workflows/android.yml) 的步骤：checkout → JDK 17 → Android SDK（`platforms;android-35`、`build-tools;35.0.0`、`ndk;27.0.12077973`）→ 解析版本号 → 写入签名配置 → 单元测试 → Android lint → `assembleRelease` → 改名并生成校验文件 → 发布 `android-v<版本>` Release。

当前 Android 包只包含 ARM64 ABI；终端原生库和 Tailscale gomobile AAR 也会同步按 ARM64 构建。发布工作流会检查 APK 的 `lib/` 目录，发现第二个 ABI 时直接失败。32 位 ARM、x86 与 x86_64 设备或模拟器不再受支持。

APK 中的原生库采用未压缩直加载布局，并关闭 R8 优化阶段，优先保证旧版 Android/OEM 系统的 ART 与原生库兼容性。所有 ELF 段仍需保持 16 KB 对齐；发布前可用 `zipalign -c -P 16 -v 4` 和 `readelf -lW` 检查。

发布后的资产：

- `jeex-terminal-0.3.87-release.apk`
- `jeex-terminal-0.3.87-release.apk.sha256`
- `checksums.txt`

文件名必须带 `release`，应用内更新器优先挑含该词的 APK 资源。

### 签名密钥

正式包用 `CN=Jeex Terminal` 证书签名，本地文件在 `/root/jeex-terminal-release/jeex-release.jks`，口令在同目录的 `key.properties`（`keyAlias=jeex`）。工作流从仓库 Secrets 读取：

| Secret | 内容 |
| --- | --- |
| `ANDROID_KEYSTORE_BASE64` | `base64 -w0 jeex-release.jks` 的输出 |
| `ANDROID_KEYSTORE_PASSWORD` | keystore 口令 |
| `ANDROID_KEY_ALIAS` | `jeex` |
| `ANDROID_KEY_PASSWORD` | 私钥口令 |

四个 Secret 缺任何一个，工作流在第一步就失败，不会退回调试签名。更换密钥后要同步替换这四项并保留旧证书备份，否则已安装用户无法覆盖升级。

### 本地正式包

```bash
cd mobile2
JEEX_VERSION_NAME=0.3.87 ANDROID_HOME=/opt/android-sdk ./gradlew :app:assembleRelease --no-daemon
```

产物为 `mobile2/app/build/outputs/apk/release/app-release.apk`，签名配置来自 `JEEX_KEY_PROPERTIES` 指向的属性文件（默认 `/root/jeex-terminal-release/key.properties`）。用 `make android-release VERSION=0.3.87` 可同时把 APK 与 `.sha256` 复制到 `dist/android/`。

## 发布后校验

1. Release 资产数量与命名符合上面的清单，`state` 全部为 `uploaded`。
2. 回下载 `checksums.txt` 与本地文件 `cmp` 比对；再回下载 APK 重新计算 SHA-256。
3. 确认 APK 的版本号与签名：

```bash
$ANDROID_HOME/build-tools/35.0.0/aapt2 dump badging app-release.apk | head -1
$ANDROID_HOME/build-tools/35.0.0/apksigner verify --print-certs app-release.apk | head -3
```

期望结果：`versionName=0.3.87`、`versionCode=387`、`Signer #1 certificate DN: CN=Jeex Terminal`，证书 SHA-256 为 `616f3040…86e4d7`。

## 只保留最新版

项目约定每个通道只保留最新一个 Release 与标签，历史版本一律清掉：

```bash
# 删除旧 Release（DELETE /repos/ttyob/jeex-terminal/releases/<id>）
curl -X DELETE -H "Authorization: Bearer $GH_TOKEN" https://api.github.com/repos/ttyob/jeex-terminal/releases/<id>

# 删除远端与本地标签
curl -X DELETE -H "Authorization: Bearer $GH_TOKEN" https://api.github.com/repos/ttyob/jeex-terminal/git/refs/tags/<tag>
git tag -d <tag>
```

删除前确认没有用户仍指向该版本；应用内更新只认最新版，历史 Release 仅用于回滚排查。

## 更新器行为

- 服务端 `GET /api/system/update` 读取发布列表，跳过 draft、prerelease 与 `android-v*`，取版本号最高的稳定 `v*` 发布。
- Android 更新器优先选择带 APK 的 `android-v*` 发布；找不到时回退到带 APK 的旧合并发布，保证老版本仍能升级。
- Windows 自更新读取同一 Release 的 `checksums.txt` 校验 EXE，失败会回滚旧程序。

## 常见问题

- **安卓工作流第一步失败**：四个签名 Secret 未配置，按上表补齐。
- **真机安装报 `INSTALL_FAILED_USER_RESTRICTED`**：HyperOS / MIUI 需在开发者选项打开「USB 安装」并确认账号授权。
- **下载 Release 资产超时**：本机代理会拦截，走 API 取 302 的 `location` 再直接下载。
- **服务端提示有新版本但 Android 更新器没反应**：两者使用不同标签线，属预期行为。

## 相关文件

- [.github/workflows/container.yml](../.github/workflows/container.yml)：服务端、Docker、Windows 发布
- [.github/workflows/android.yml](../.github/workflows/android.yml)：Android 发布
- [internal/api/update.go](../internal/api/update.go)：服务端更新检查
- [AppUpdater.kt](../mobile2/app/src/main/java/app/jeex/terminal/feature/update/AppUpdater.kt)：Android 更新检查
- [packaging/fnos/build.sh](../packaging/fnos/build.sh)：fnOS 安装包构建

