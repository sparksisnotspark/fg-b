# FG-B 指纹浏览器管理（单机开源版）

纯 Go 桌面客户端（**MyGo native UI**）+ 本地 SQLite 单用户存储。免登录、免服务器，开箱即用；用于管理魔改版 YSbrowser 的指纹环境、代理、分组与平台账号。

> 当前仅支持命令行（CLI）模式，并与内建 API 服务同时运行，无需切换。设置页只保存 CLI 配置；旧版本 Local API 兼容代码仅用于读取历史数据。

## 功能

- **浏览器窗口（CLI）**：直接拉起魔改版 YSbrowser（`selfshore/YSbrowser` / `yuese-code/YSbrowser`，入口通常为 `YSbrowser.exe` 或 `chrome.exe`），每个环境使用独立 `--user-data-dir`，指纹与代理通过命令行参数传入。
  - 环境启动前会清理旧的 `DevToolsActivePort` 文件，避免误连残留进程。
  - 退出桌面端时会结束本实例拉起的全部浏览器进程并关闭代理中继。
- **分组管理**：窗口分组增删改查、排序、复制、搜索；分组窗口数实时统计（仅统计 CLI 环境）；重命名同步环境分组，删除分组后环境自动变为未分组。
- **窗口排列（Windows）**：在环境列表勾选后点击「窗口排列」，对当前勾选且正在运行的本机环境窗口批量**宫格排列**（自适应屏幕工作区，或自定义起始 X/Y、宽高、每行个数、横纵间距）、**对角线排列**（自定义偏移）或**最小化所选窗口**。通过 Win32 窗口句柄直接移动/缩放，不依赖启动参数，也不改变标签页或环境数据。
- **账号管理**：记录平台账号（账号类型、用户名、密码、邮箱、手机号、平台 UID、主页、2FA 密钥、恢复邮箱、备注），支持一个环境绑定多个账号（多对多关联，删除环境或账号时自动清理关联关系）。
- **代理管理与代理链**：
  - HTTP / SOCKS5 代理增删改查、粘贴 `协议://主机:端口:账号:密码` 自动解析、出口 IP 与归属地测试（直连测试不依赖 YSbrowser API Key）。
  - 支持全局外层转发（系统代理或指定代理）。开启后通过本机回环 SOCKS5 中继（`127.0.0.1` 随机端口）把「环境代理 → 外层代理」串联成链，并处理代理认证；环境代理测试也会按当前代理链检测。
- **指纹设置**：`fpseed`（`--fpseed`）、时区（`--timezone`）、语言（`--lang` / `--accept-lang`）、`--chrome-version`、`--platformversion`、User Agent 预览与随机指纹生成。
- **附加参数与启动项**：支持自定义附加启动参数与启动标签页 URL；禁止在附加参数中覆盖 `--user-data-dir`、`--proxy-server`、`--remote-debugging-port`、`--fpseed` 等托管参数（单横线 `-proxy-server`、下划线 `--proxy_server`、斜杠 `/proxy-server` 等等价写法同样拦截，WebRTC 防泄漏策略参数可显式覆盖）。启动标签页与全局启动页仅接受 `http://` 或 `https://` 网址，拒绝以 `-`/`/` 开头的开关注入。全局支持禁图（`--blink-settings=imagesEnabled=false`）与额外启动页 URL。
- **代理密码不落浏览器命令行**：环境代理带有账号或密码时，启动浏览器会自动经过本机 `127.0.0.1` 随机端口的 SOCKS5 中继完成上游认证，Chromium 只接收 `--proxy-server=socks5://127.0.0.1:<port>`，不再写入 `--proxy-auth=账号:密码`，避免本机其他进程通过命令行读取泄露代理密码。
- **WebRTC 防泄漏**：默认附加原生参数 `--webrtc-ip-handling-policy=disable_non_proxied_udp`（禁非代理 UDP 直连）；环境使用代理时（含全局外层代理的本地中继）同时附加 YSbrowser 的 `--webrtc-ip-policy=proxy`（ICE 只走代理路径，代理失败不回退直连）。两者可在附加启动参数中分别用 `--webrtc-ip-handling-policy` / `--webrtc-ip-policy` 显式覆盖。直连（无代理）环境不附加 `--webrtc-ip-policy=proxy`，避免禁掉直连 WebRTC 联网。
- **CDP**：启动环境固定附加 `--remote-debugging-port=0`（系统自动分配空闲回环端口），从 profile 目录的 `DevToolsActivePort` 文件读取调试端口与 WS 路径。
- **内建 API 模式**：桌面端内置本机 HTTP 服务，默认首次启动自动开启并生成随机 API Key，监听 `127.0.0.1:54033`。可在设置页启停、修改监听端口、查看 API Key、开启远程访问（`allowRemote`，绑定非回环地址）。配置保存在配置目录的 `builtin-api.json`。
  - 接口（除 `/healthz` 外均需请求头 `X-API-Key`）：
    - `GET /healthz`：存活检查（免鉴权）
    - `GET /api/status`：服务版本、运行中浏览器数、运行时长
    - `GET /api/environments`：环境列表与运行状态
    - `POST /api/browser/open`：按 `environmentId` 或 `browserId` 启动环境（已运行时返回 409）
    - `POST /api/browser/connect`：为已通过桌面端启动的运行中环境获取 CDP 连接信息
    - `POST /api/browser/close`、`POST /api/browser/close/{id}`：关闭环境
    - `POST /api/proxies/test`：测试代理出口 IP 与归属地
    - `POST /api/browser/arrange`：批量排列或最小化本机运行中的窗口（Windows）。请求体字段：`environmentIds`（环境记录 ID 数组，留空或不传、甚至空请求体都表示当前全部运行中的 CLI 环境）、`mode`（`auto_grid` 自适应宫格[默认]、`grid` 自定义宫格、`diagonal` 对角线排列、`minimize` 最小化），以及可选几何参数 `x`/`y`（默认 20/20）、`width`/`height`（默认 800/600，最小 200×150）、`cols`（默认 3）、`gapX`/`gapY`（默认 20/20）、`offsetX`/`offsetY`（默认 60/50），未传的字段用默认值、显式传 `0` 生效。返回 `{"arranged":2,"matched":2,"rects":[{"x":0,"y":0,"w":960,"h":1040},...]}`；未匹配到运行窗口返回 200 且 `arranged=0`；非法模式或尺寸参数返回 400。仅作用于本软件进程跟踪的窗口，与界面勾选框无关。
  - **CDP 票据转发**：`open` / `connect` 返回的 `ws` / `http` / `cdpUrl` 指向内建 API 端口的 `/cdp/{ticket}` 地址，而不是浏览器真实调试端口。票据 1 分钟内有效，仅支持 `/json/version` 发现与 WebSocket 升级（升级成功即消费），拒绝携带 `Origin` 头的请求，由服务端反代到本机 `127.0.0.1` 真实 CDP，避免向外暴露调试端口或 API Key。
- **多语言**：简体中文 / English，设置页切换立即生效。

## 运行

环境要求：Go 1.27+；本机有可用的魔改版 YSbrowser（或使用打包内置内核）。

```sh
go tool mygo dev     # 开发运行
go tool mygo build   # 打包到 dist/<os>-<arch>/
```

首次使用：进入「系统设置」填写 `YSbrowser.exe`（或 `chrome.exe`）路径与可选的 Profiles 根目录（留空使用默认目录 `%APPDATA%\fg-b\profiles`），点击「保存并刷新」。若未填写执行文件路径且安装包内置了内核，程序会自动探测使用安装目录下的 `Chrome-bin/YSbrowser.exe`（或 `chrome.exe`）。

> 指纹私有参数（`--fpseed`、`--chrome-version`、`--platformversion` 等）依赖魔改版 YSbrowser 内核；普通 `chrome.exe` 无法提供完整指纹修改效果。

## 本地数据

所有数据保存在本机配置目录的单用户 SQLite 数据库（WAL 模式、开启外键约束），无需登录：

```
%APPDATA%\fg-b\local.db          # 窗口、分组、代理、账号、环境-账号绑定、设置（Windows）
%APPDATA%\fg-b\builtin-api.json  # 内建 API 配置与 API Key（明文保存）
%APPDATA%\fg-b\profiles\         # 默认浏览器 profile 根目录（未自定义 Profiles 根目录时）
```

其他系统路径为 `os.UserConfigDir()/fg-b/`（如 Linux 下 `~/.config/fg-b/`）。

- 从早期版本升级时，若检测到 `users` 表和带 `user_id` 的旧 `groups` 表，首次启动会在事务中自动迁移为单用户 schema：优先取 `local@fg-b.local`（不存在则取首个用户）的设置、分组、代理、账号、环境与绑定关系，迁移完成后清理临时改名的 `legacy_*` 旧表。
- 浏览器 profile 目录由设置项 `Profiles 根目录` 决定，留空时使用上述默认 profiles 目录。
- **安全提示**：账号密码、2FA 密钥、代理密码均明文存储在 `local.db` 中，请妥善保管本机数据文件。内建 API 远程访问仅使用明文 HTTP，在非可信网络开启 `allowRemote` 有凭据泄露风险。

## 目录结构

```
main.go                                    桌面端入口、内嵌图标、窗口创建与生命周期钩子
internal/app/                              桌面应用主体按职责拆分的同包文件：
  app.go, app_*.go                         应用状态、数据刷新及环境/代理/分组/账号/启动设置逻辑
  view.go, view_*.go                       界面壳层及各页面/弹窗视图
  env_selection.go, proxy_selection.go     环境与代理列表选择状态
  browser_runtime.go                       环境启停编排、状态快照与全局代理链解析
  builtin_api*.go                          内建 API 生命周期、鉴权、Controller 与窗口排列接口
  cdprelay.go, proxy_chain.go              CDP 反向代理接线与代理链地址查询
  window_actions.go                        窗口排列弹窗与批量操作
  brand.go, export.go                      侧栏品牌图标注入与主程序生命周期出口
internal/config/                            配置目录、默认 profiles 路径、内置内核探测、builtin-api.json 读写
internal/store/                             单用户本地 SQLite 数据层与旧版本数据库迁移
internal/browser/                           CLI 启动参数与 profile 管理、浏览器进程跟踪、窗口布局/放置、系统代理读取
internal/proxy/                             本机回环 SOCKS5 代理链中继（串联环境代理与外层代理）
internal/cdprelay/                          CDP 一次性票据与 WebSocket 反向代理
internal/browserapi/                        内建本机 HTTP API 服务端
internal/legacyys/                          历史 Local API 客户端与启动器（仅旧数据兼容，主流程不走这里）
internal/apitypes/                          前后端共享 JSON 类型
locales/                                    多语言目录与生成的 catalog
scripts/test_cdp_baidu.py                   通过内建 API 启动环境并用 Playwright 连接 CDP 截图的验证脚本
```

## 构建与测试

```sh
go test ./...
go vet ./...
go tool mygo i18n check -generated
```

Windows 打包产物位于 `dist/windows-amd64/`。`mygo.json` 的 `resources` 会把 `YSbrowser/Chrome-bin` 打进安装包；该内核目录已在 `.gitignore` 中忽略，需要自行准备并放置到仓库根目录下，仓库本身不附带内核二进制。
