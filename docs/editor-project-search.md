# 编辑器远程内容搜索

项目搜索使用 `POST /api/sftp/{hostID}/search/stream?session=...`，响应为逐行 JSON（NDJSON）。沿用登录、CSRF、工作区锁与终端所属主机验证。指定会话时复用终端 SSH transport，为搜索创建独立 exec channel，不操作终端输入。

- 优先在远程目录执行 `rg --json --line-buffered --no-config`，内容匹配在远程完成。
- 无 rg 时在远程执行内嵌 Python 3 脚本；无工具时明确报错，不自动安装软件。
- Python 在 Git 工作区使用 `git ls-files` 解析 Git 忽略规则；非 Git 目录无法解析忽略规则时发出提示。Python 正则与 rg 正则语法有差异，降级时提示所用引擎。
- 默认遵守忽略规则且不含隐藏文件，可分别开启。固定排除 `.git` 元数据；不再按目录名称跳过 build、vendor 等目录。
- 不再先生成最多 2 万文件的清单，不使用旧 SFTP 读取总量、单文件 2 MiB 或 45 秒搜索上限。旧 JSON 搜索接口保留供符号引用等既有调用使用。

## 流事件

`start` → `engine` → `matches` / `progress` / `warning` → `done` 或 `error`。

- `matches` 包含一批结果：绝对路径、1 起始行列、截取的上下文和高亮范围。列和高亮范围为 UTF-16 单位，支持中文及 emoji。
- 最多每 100ms 刷新待发送结果；连续结果达到 64 条时提前发送，每秒发送状态心跳。设置 `X-Accel-Buffering: no`。
- `done` 包含已完成文件数、返回命中数、耗时和 `limited`。`error` 之前收到的结果仅代表部分结果；连接提前结束也视为未完成。
- 默认展示 5,000 处，可提高至 100,000 处。发现超过上限时终止搜索并明确标记，不静默截断。提高上限会重新搜索，并非从原位置续传。
- 每个 SSH JSON 行保护上限为 16 MiB；超长行或传输错误明确报错。诊断输出保留最多 16 KiB，独立于结果流。
- 请求取消、客户端断开、达到上限或写入失败时，发送 SSH KILL 信号并关闭独立 channel；不关闭共享终端连接。

## 交互

筛选与替换默认折叠，替换模式才显示复选框。输入条件变化会取消当前搜索并清除旧结果。每文件默认渲染 100 处、默认展示 100 个文件，可继续展开；计数包含全部已接收结果。

点击命中会等待编辑器就绪，自动滚动到对应位置、选中该处内容，并持续高亮当前文件内的关键词（Esc 清除）。首次加载期间连续点击以最后一次位置为准；上下按钮和 F4 / Shift+F4 导航。项目搜索针对远程已保存内容；未保存的编辑内容不参与搜索，可能影响跳转位置。

## 验证

- `go test ./internal/api ./internal/agent`
- `go test -race ./internal/agent -run TestWorkspaceSSH`
- `npm --prefix web run test:project-search`
- `npm --prefix web run test:editor-search-navigation`
- `make web` / `make server`

浏览器测试截图写入 `.tmp/project-search/`。
