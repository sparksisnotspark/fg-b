# FG-B 指纹浏览器管理

> **赞助商与 Windows 环境配置建议**
>
> 在 Windows 虚拟机（如 VMware / Hyper-V）、云桌面或本地独立主机上批量运行多开指纹浏览器环境时，建议使用正版激活的操作系统以获得完整的系统功能与安全性。
> 本项目由 **[MYCDKS](https://mycdks.com/)** 提供支持 —— 专注提供 Windows 10 / Windows 11（家庭版 / 专业版）及 Microsoft Office（2016–2024 专业增强版）全球数字激活密钥。如果你正在为多账号环境部署新的 Windows 系统，可前往 **[mycdks.com](https://mycdks.com/)** 选购，结账时输入优惠码 **`c30`** 可享 7 折优惠（30% OFF）。

[English](README.md)

纯 Go 桌面客户端（**MyGo native UI**）+ 多租户 Go HTTP 服务 + SQLite。带账号登录/租户隔离、代理管理与绑定、指纹环境管理。

桌面端「设置」里还内置了一套属于本项目自己的**内建 API 模式**（本机 HTTP 服务 + API Key 鉴权，默认 `127.0.0.1:54033`），可直接用 API 启动/关闭命令行模式环境，不依赖商业版 YSBrowser。

界面支持**多语言（简体中文 / English，可跟随系统）**：登录/注册页和「系统设置 → 界面语言」都可切换，修改立即生效并由 MyGo 记住选择。

桌面端固定使用**命令行模式**拉起魔改版 YSbrowser（`selfshore/YSbrowser`，现 `yuese-code/YSbrowser`，入口通常为 `YSbrowser.exe` 或 `chrome.exe`）：不需要 API Key，每个环境用独立 `--user-data-dir`，指纹与代理全部通过命令行参数传入。设置页已**移除商业版 Local API 切换**，只显示命令行模式设置；`internal/ys` 中的商业版 Local API 客户端代码仅作历史兼容保留（`ysMode=api` 不再能从界面选择）。

## 目录结构

```
main.go, app.go, view.go, client.go, session.go, cli.go   桌面端（MyGo native UI + 命令行进程管理）
builtin_api.go, browser_runtime.go                        内建 API 模式服务端接入、配置与共享启动/关闭核心
i18n.go                                                   界面语言选择、选项/错误文案映射与语言切换后的状态刷新
locales/                                                  多语言消息目录（zh-Hans.json、en.json）与生成的 catalog_gen.go
cmd/server/main.go                                        多租户 Go HTTP 服务
internal/api/                                             登录/租户/分组/代理/环境 HTTP 接口
internal/store/                                           SQLite 持久化（按 user_id 隔离）
internal/apitypes/                                        前后端共享 JSON 类型
internal/ys/                                              Local API 模式客户端与启动器
internal/browserapi/                                      内建 API 模式的本机 HTTP 服务（鉴权、环境列表、启停、代理测试）
```

- 桌面端：MyGo native UI，界面/交互全 Go 代码；主界面为比特浏览器风格左右布局（左侧导航：首页 / 浏览器窗口 / 分组管理 / 账号管理 / 代理IP / 系统设置，右侧白色内容面板 + 顶部状态栏）；分组页对齐比特浏览器（窗口分组、分组名称/排序/分组窗口数/归属/创建时间/操作，添加、编辑、复制、删除、搜索）；账号管理页用于记录平台账号（账号类型、用户名、密码、邮箱、手机号、平台UID、主页URL、2FA密钥、恢复邮箱、备注），支持搜索、编辑、删除，并按租户隔离；支持环境列表搜索与状态筛选、代理列表搜索。会话 Token 存在用户配置目录 `fg-b/session.json`；设置（模式、执行文件路径、profiles 根目录、可选 API Key）随租户保存在服务端。
- 服务端：`net/http` + SQLite（`modernc.org/sqlite`，纯 Go）；bcrypt 密码哈希；随机会话 Token 只存 SHA-256，30 天过期；代理与环境记录按 `user_id` 隔离。
- 数据库迁移：启动时自动补齐新增列，旧 `fgb.db` 可直接升级（旧环境记录标记为 `api` 模式）。

## 命令行模式（默认）

每个环境是一条租户级记录，包含：名称、分组、代理绑定、`user-data-dir`、`fpseed`、时区、语言、默认标签页、附加启动参数。
- 分组为租户级记录（`groups` 表）：名称、排序（数字越小越靠前）、归属当前租户账号、创建时间；分组窗口数实时统计 CLI 环境；重命名分组同步更新环境的分组名；删除分组时其下环境自动变为未分组。

启动时拼出的参数（`cli.go` 的 `buildCLIArgs`）：

```
YSbrowser.exe --no-first-run --no-default-browser-check \
  --user-data-dir=<profilesRoot>/<name>-<id> \
  --fpseed=<seed> --timezone=<tz> --lang=<lang> --accept-lang=<accept-lang> \
  --webrtc-ip-handling-policy=disable_non_proxied_udp   # 默认附加，防止 WebRTC 绕过代理泄露真实 IP
  --proxy-server=http://host:port          # 或 socks5://host:port
  --proxy-auth=username:password           # 有代理凭据时
  <tabs...> <extraArgs...>
```

### WebRTC 防真实 IP 泄漏

Chromium 的 WebRTC 会用独立 UDP 套接字直连 STUN 服务器，默认不经过 `--proxy-server`：实测未加保护时，即使 HTTP 代理正常，ICE 候选里仍会出现本机真实公网 IP 的 `srflx` 候选。命令行模式现在**默认附加** `--webrtc-ip-handling-policy=disable_non_proxied_udp`（Chromium 命令预置项开关），在该魔改版 Chromium 154 上实测 ICE 候选为空，不产生 `srflx` 泄漏；对已有旧 profile 同样生效，重新启动环境即可。

- 实测中 `--force-webrtc-ip-handling-policy=...`、`--webrtc-ip-policy=...`、`--disable-webrtc` 在此版本均不能阻止泄漏，只有 `--webrtc-ip-handling-policy=disable_non_proxied_udp` 有效
- 创建/编辑窗口采用比特浏览器式左侧图标导航，但**不是分页切换**：所有区块在同一个连续滚动页面中，点击左侧图标会像网页 `#fragment` 锚点一样滚动定位到对应区块（并在滚动时自动高亮当前区块）：**基础设置**（名称/代理/分组）、**指纹设置**（浏览器与系统、`fpseed`）、**区域与网络**（时区/语言/打开指定网址）、**高级设置**（附加启动参数、WebRTC 与启动参数说明）；页面底部保留锚点滚动余量，确保最后一节也能滚到顶部；API 历史模式字段集中在基础设置
- 「指纹设置 → 浏览器与系统」展示浏览器（固定 YSbrowser）、浏览器内核版本（`--chrome-version`，影响 UA 与 Client Hints）、设备（当前命令行内核仅支持 PC，Android/iOS 置灰）、操作系统（主机 OS）、操作系统版本（`--platformversion`）、User Agent 实时预览（含「换一换」）；版本字段会持久化到服务端并在启动时传入
- 创建/编辑窗口的「指纹设置」里新增了说明提示
- 如果确实需要 WebRTC（语音/视频通话），在环境的「附加启动参数」中写 `--webrtc-ip-handling-policy=default` 即可覆盖默认保护（此时会放开非代理 UDP，存在真实 IP 泄漏风险；如需既通话又不泄漏，需要支持 UDP 中继/TURN 的代理方案）
- 其他建议：在浏览器站点权限里禁止摄像头/麦克风权限可进一步减少网站触发 WebRTC 的机会；可用 `https://browserleaks.com/webrtc` 验证是否还出现非代理 IP

- 不调用 Local API、不使用 API Key、不需要 `--api-key`。
- 「分组管理」页支持添加分组（分组名称、排序、归属用户说明）、编辑（名称/排序）、复制（自动生成唯一副本名称）、删除（有窗口时提示窗口将变为未分组）与搜索；添加/编辑分组弹窗按比特浏览器布局。
- 「账号管理」页记录各平台账号：账号类型（Twitter、Facebook、Instagram、TikTok 等）、用户名、密码、邮箱、手机号、平台UID、主页URL、2FA密钥、恢复邮箱与备注；支持搜索、编辑与删除，数据存于 `accounts` 表并按 `user_id` 隔离。
- 命令行模式的创建/编辑窗口弹窗提供「绑定账号」多选下拉框，可同时勾选当前租户的多个平台账号；绑定关系保存在 `environment_accounts` 关联表（接口字段 `accountIds`），并在环境列表的名称下方显示（如「账号：Twitter · alice_tw, Facebook · bob_fb」）；账号改名后显示同步更新，删除账号时自动解除该账号的绑定。点击窗口名称或「账号：...」账号行会打开只读的「窗口详情」弹窗：展示完整浏览器窗口信息（分组、状态、代理、Profile ID/目录、内核与系统版本、fpseed、时区、语言、标签页、附加参数、最近出口 IP），并附带每个绑定账号的完整信息（含密码与 2FA 密钥）。
- 「代理」页支持新增、**编辑**、删除与测试；「测试」在命令行模式下由 Go 直接经代理请求 `ip-api.com` 获取出口 IP（支持 http/socks5 与用户名密码认证），不依赖 YSBrowser 启动。
- 环境列表展示所属分组，提供「编辑」：可修改名称、分组、代理绑定、`fpseed`、时区、语言、标签页与附加参数，保持 `profileDir` 与运行状态不变；运行中的环境需先关闭再编辑。
- 环境列表支持多选操作：每行复选框、表头首列与行复选框对齐的「全选」复选框（仅勾选当前搜索/状态/分组筛选下可见的环境，部分选中显示半选）、「取消选择」，选中后出现批量工具栏，可「批量启动」未运行的环境、「批量关闭」运行中的环境或「批量删除」选中的环境，并汇总成功/失败数量；批量启停与单行操作共用同一套启动/关闭核心；批量删除会先弹出确认框，确认后先关闭运行中的选中环境，再删除服务端记录并清理各自本地 profile 目录，完成后清空对应勾选。
- 创建/编辑窗口弹窗对齐比特浏览器：大尺寸左右栏布局、基础设置与指纹设置卡片、两列表单、打开指定网址多行输入、一键随机生成指纹配置；代理支持「直连模式（不设置代理）」。
- 添加/编辑代理弹窗对齐比特浏览器：代理类型/主机/端口/账号/密码、粘贴 `协议://主机:端口:账号:密码` 自动解析、代理检测（保存前测试）、校验重复项、备注。
- 启动后同样会经代理查询出口 IP 并写入该环境记录；关闭时结束整个进程树（Windows 下 `taskkill /T`）。
- 删除环境时会结束其进程、删除服务端记录，并在路径位于 profiles 根目录内时清理本地 `user-data-dir`。
- 附加启动参数不允许覆盖 `--user-data-dir`、`--proxy-server`、`--proxy-auth`、`--fpseed`（这些由环境配置生成）。
- 运行状态由当前桌面端跟踪（重启桌面端后已知进程丢失，会显示未启动；再次启动会复用同一用户目录）。

## 商业版 Local API（历史兼容，设置页已移除切换）

- 旧版本曾在「设置」里提供 `Local API（API Key）` 切换；现已从界面移除，桌面端默认始终使用命令行模式，不会连接 `54032` 服务。
- 保留的 `internal/ys` 客户端仍覆盖商业版 Local API 的 `54032` 接口（环境/分组/代理测试等），仅用于历史数据兼容与测试；普通使用不需要安装商业版或填写平台 API Key。

## 内建 API 模式（本项目）

本项目自己的本机 HTTP API 与命令行模式**同时运行**，不需要任何模式切换；设置页仅显示当前固定为命令行模式，并单独提供内建 API 配置卡片：

- **默认开启**：首次登录时若没有 `builtin-api.json`，会自动生成 API Key、保存配置并启动服务（`127.0.0.1:54033`）；登录后自动随桌面端启动，主界面顶部同时显示「命令行模式」和「内建 API」徽章；用户显式关闭后不再自动开启
- 默认监听 `127.0.0.1:54033`（与商业版 Local API 的 `54032` 区分），可在「系统设置 → 内建 API 模式」卡片修改监听地址/端口/Key 或关闭；新增「允许远程访问（非回环监听 + CDP 转发）」开关，**默认关闭**：关闭时始终只监听 `127.0.0.1` （上方监听地址会保存但不生效）；开启后才按监听地址绑定（如局域网 IP 或 `0.0.0.0`）
- API Key 可在界面填写或点击「随机生成」自动生成；所有 `/api/*` 接口需带请求头 `X-API-Key: <key>`（也支持 `Authorization: Bearer <key>`）
- 配置保存在用户配置目录 `fg-b/builtin-api.json`（与 `session.json` 同目录），启用状态下每次登录桌面端自动启动；退出登录或关闭桌面端后服务停止
- 服务与桌面端命令行模式共用同一套启动/关闭核心（`launchCLIProcess` / `closeCLIProcess`）：按环境参数拼装 `--user-data-dir`、`--fpseed`、`--timezone`、`--lang`、`--accept-lang`、`--proxy-server`、`--proxy-auth` 等参数拉起魔改版 YSbrowser，跟踪进程、经代理查询出口 IP 并同步服务端状态
- **手动、批量和 API 启动命令行模式浏览器时均自动启用 CDP**：附加 `--remote-debugging-port=0`（随机回环端口，仅 `127.0.0.1`），等待并读取 profile 中的 `DevToolsActivePort`，在打开结果中返回 `ws` / `http` / `cdpUrl` / `debugPort`，可直接用 Playwright `connectOverCDP` 等 CDP 客户端接管。更新前已打开的窗口需重新启动一次才能启用 CDP
- **API 和 CDP 共用设置中的监听端口**。每个浏览器在本机使用独立的回环调试端口，客户端通过同一服务的 `/cdp/{ticket}` 连接。请使用受限网络或 VPN，避免将明文 API Key 和连接地址暴露到公网。
- 只列出并可启动 `mode=cli` 的命令行模式环境；需要先在桌面端保存 YSbrowser 可执行文件路径

接口（`/healthz` 无需鉴权，其余需要 API Key）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 `{"status":"ok"}` |
| GET | `/api/status` | 服务版本、运行中的浏览器数量、运行时长 |
| GET | `/api/environments` | 当前账号的命令行模式环境列表（含 `running`、`lastIp`） |
| POST | `/api/browser/open` | 启动环境：`{"environmentId": 3}` 或 `{"browserId": 1700000000100}`，返回出口 IP、地区与 CDP 连接地址 |
| POST | `/api/browser/connect` | 参数同 open，为已运行的环境获取新连接，支持桌面单开及批量启动。尚未建立 CDP 会话时返回 409 |
| POST | `/api/browser/close` | 关闭环境：`{"environmentId": 3}` 或 `{"browserId": ...}`；也支持 `POST /api/browser/close/{environmentId}` |
| POST | `/api/proxies/test` | 测试代理：`{"type":"http","host":"127.0.0.1","port":7897,"username":"","password":""}` |

示例：

```sh
curl -H "X-API-Key: <你的 API Key>" http://127.0.0.1:54033/api/environments
curl -X POST -H "X-API-Key: <你的 API Key>" -H "Content-Type: application/json" \
  -d '{"environmentId":3}' http://127.0.0.1:54033/api/browser/open
curl -X POST -H "X-API-Key: <你的 API Key>" http://127.0.0.1:54033/api/browser/close/3
```

错误响应为 `{"error":"..."}` 并带对应 HTTP 状态码（`400` 参数/配置错误、`401` Key 无效、`404` 环境不存在、`409` 已运行/未运行、`502` 代理测试失败）。

> 安全提示：内建 API 默认只监听 `127.0.0.1`。改为 `0.0.0.0` 或局域网 IP 后，API（HTTP 明文 + API Key）和 CDP 转发端口都会暴露到网络；CDP 端口没有鉴权，能连上即可完全控制浏览器。仅在可信内网使用，并配合系统防火墙或 VPN。

### 用 Playwright / CDP 操控 API 打开的浏览器

`/api/browser/open` 的响应在原有字段外增加了 CDP 信息（字段名与比特浏览器 `/browser/open` 返回的 `ws`、`http` 保持兼容；`http` 不带协议头）：

```json
{
  "environment": {"id": 3, "profileName": "kaixin", "running": true},
  "ip": "57.183.60.183",
  "location": "Tokyo, Tokyo, JP",
  "ws": "ws://127.0.0.1:54033/cdp/<ticket>",
  "http": "127.0.0.1:54033/cdp/<ticket>",
  "cdpUrl": "ws://127.0.0.1:54033/cdp/<ticket>",
  "debugPort": 54033
}
```

- `debugPort` 是 API 监听端口。每个连接凭证有效期 60 秒，只能发起一次 WebSocket 连接。已建立的连接不受这 60 秒限制。断开后通过 `connect` 重新获取地址，无需重启浏览器。
- `ws` / `cdpUrl` 可直接传给 Playwright。`http` 需在完整返回值前添加 `http://` 并保留凭证路径，支持 `/json/version` 发现。请勿记录完整凭证。
- 接管的是**同一个已启动浏览器**：代理、时区、语言、`fpseed`、WebRTC 防泄漏参数、登录状态都继续沿用

JavaScript（`npm i playwright-core` 或 `playwright`）：

```js
const { chromium } = require('playwright-core');

const headers = { 'X-API-Key': process.env.FGB_API_KEY, 'Content-Type': 'application/json' };
const res = await fetch('http://127.0.0.1:54033/api/browser/open', {
  method: 'POST', headers, body: JSON.stringify({ environmentId: 3 }),
});
const open = await res.json();          // open.ws / open.http / open.cdpUrl

const browser = await chromium.connectOverCDP(open.ws);
const context = browser.contexts()[0];
const page = context.pages()[0] || (await context.newPage());
await page.goto('https://example.com');
console.log(await page.title());

// browser.close() 只断开 Playwright 连接，不关闭指纹浏览器
await browser.close();
// 需要关闭浏览器时调用：
// await fetch(`http://127.0.0.1:54033/api/browser/close/${open.environment.id}`, { method: 'POST', headers: { 'X-API-Key': process.env.FGB_API_KEY } });
```

Python（`pip install playwright`，无需 `playwright install`）：

```python
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.connect_over_cdp(open_result["ws"])
    context = browser.contexts[0]
    page = context.pages[0] if context.pages else context.new_page()
    page.goto("https://example.com")
    print(page.title())
    browser.close()  # 仅断开连接
```

AI Agent / MCP 可将 `cdpUrl` 传给 Playwright MCP：`npx @playwright/mcp@latest --cdp-endpoint <cdpUrl>`（或使用支持 CDP 的自动化工具/脚本）；已用 Playwright `1.66.1` 实测连接成功，环境时区/语言为配置值、页面出口 IP 走代理、WebRTC 候选为空。

## 多语言（i18n）

桌面端界面文案全部走 MyGo 的消息目录（`mygo.json` 的 `i18n`，源语言 `zh-Hans`）：

- 目前内置 **简体中文**（`locales/zh-Hans.json`，源语言）与 **English**（`locales/en.json`），共 330+ 条消息，支持占位符与英文复数
- 登录/注册页右上角和「系统设置 → 界面语言」都有语言选择器，可选项：跟随系统 / 简体中文 / English；切换后与 MyGo 控件一起即时重绘，窗口标题同步更新
- 语言选择由 MyGo 持久化（用户数据目录的 `locale` 文件），下次启动自动沿用；MyGo 的界面控件的多语言翻译由目录生成代码自动引入
- 登录后的切换会触发一次状态刷新，使顶部 YSBrowser 状态等已生成文本同步为新语言
- 新增语言：在 `locales/` 增加同名 BCP 47 目录（如 `ja.json`），翻译全部键，运行 `go tool mygo generate` 生成访问器，并在 `i18n.go` 的 `languageOptions` / `languageOptionLabel` 中登记，再执行 `go tool mygo i18n check -generated .` 校验

校验命令：

```sh
go tool mygo i18n check .
go tool mygo i18n check -generated .
go tool mygo generate
```

## 环境要求

- Go 1.27+（`go.mod` 要求 1.27；Go 1.26.4 可自动下载 1.27.3 工具链）
- 命令行模式：本机有魔改版 YSbrowser 可执行文件
- 无需商业版 YSBrowser Local API（设置页已移除该切换，内建 API 模式直接使用命令行启动器）
- 桌面端开发/打包使用 `go tool mygo`（已固定在 `go.mod`：`v1.0.0-beta.13`）

## 运行

### 1. 启动多租户服务

```sh
go run ./cmd/server -addr :8080 -db fgb.db
# 或已构建的二进制
./build/server/fg-b-server.exe -addr :8080 -db fgb.db
```

环境变量：`FGB_ADDR`、`FGB_DB`。

### 2. 桌面端

```sh
go tool mygo dev     # 开发
go tool mygo build   # 打包到 dist/<os>-<arch>/
```

Windows 构建产物：`dist/windows-amd64/FG-B 指纹浏览器管理.exe` 与安装包 `fg-b-setup-0.1.0-amd64.exe`；`mygo.json` 的 `resources` 会把 `YSbrowser/Chrome-bin` 一起打进安装包（安装后位于可执行文件旁的 `Chrome-bin/`），程序启动时若未配置 YSbrowser 路径会自动使用内置的 `Chrome-bin/YSbrowser.exe`。

### 3. 首次使用（命令行模式）

1. 打开桌面端，服务器地址默认 `http://127.0.0.1:8080`，注册账号（自动创建租户）并登录。
2. 进入「设置」，默认即「命令行模式（魔改 YSbrowser）」：填写 `YSbrowser.exe`（或 `chrome.exe`）路径与可选的 profiles 根目录（留空使用 `%APPDATA%\fg-b\profiles`），点击「保存并刷新」。
3. 「分组管理」页点击「添加分组」，填写分组名称与排序（数字越小越靠前），可编辑、复制或删除。
4. 「代理」页添加 http/socks5 代理，可点「测试」验证出口 IP。
5. 「浏览器窗口」页点击「创建窗口」：选择分组（可选「不分组」）、代理，填写名称、可选 `fpseed`（留空自动生成）、时区/语言、标签页与附加参数，创建后点击「启动」直接拉起浏览器，显示「运行中」与出口 IP。
6. 支持关闭进程、删除环境（同时清理本地 profile 目录）。

设置页已移除商业版 Local API 切换，只需保持命令行模式并在「内建 API 模式」卡片管理内建 API（默认开启）。

## HTTP API

除注册/登录/登出和 `/healthz` 外，均需 `Authorization: Bearer <token>`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/auth/register` | 注册并创建租户，返回 token + user |
| POST | `/api/auth/login` | 登录 |
| POST | `/api/auth/logout` | 注销当前会话 |
| GET | `/api/me` | 当前用户与设置（`ysMode`、`ysPath`、`profilesDir`、`ysApiKey`） |
| PUT | `/api/me/settings` | 保存接入模式（`cli`/`api`）、执行文件路径、profiles 目录、可选 API Key |
| GET/POST | `/api/groups` | 分组列表（按排序升序，含分组窗口数）/ 新增 |
| PUT/DELETE | `/api/groups/{id}` | 更新分组（同步环境分组名）/ 删除（其下环境变为未分组） |
| GET/POST | `/api/accounts` | 账号列表 / 新增（平台账号记录，租户隔离） |
| PUT/DELETE | `/api/accounts/{id}` | 更新 / 删除账号 |
| GET/POST | `/api/proxies` | 代理列表 / 新增 |
| PUT/DELETE | `/api/proxies/{id}` | 更新 / 删除（删除时解绑环境） |
| GET/POST | `/api/environments` | 租户环境列表 / 新增或按 `(user_id, browserId)` upsert；`mode` 为 `cli` 或 `api` |
| PUT/DELETE | `/api/environments/{id}` | 更新运行状态与出口 IP / 删除记录 |
| PUT | `/api/environments/{id}/config` | 编辑 CLI 模式环境的名称、分组、代理、`fpseed`、时区/语言、标签页与附加参数（不改 `profileDir`） |

环境 JSON 关键字段：`mode`、`browserId`、`profileId`、`profileName`、`group*`、`proxyId`、`accountIds`、`tabs`、`status`、`lastIp`、`profileDir`、`fpseed`、`timezone`、`lang`、`acceptLang`、`extraArgs`。

命令行模式的启动/停止/出口 IP 查询/目录清理都在桌面端完成；服务端只做租户级配置与记录持久化。Local API 模式的浏览器操作由桌面端调用本机 YSBrowser Local API 完成。

## 测试

```sh
go test ./...
go vet ./...
```

覆盖：

- 服务端：认证/会话、租户隔离、分组 CRUD（排序、窗口计数、重命名同步、删除解绑、租户隔离）、代理 CRUD、API 模式环境同步、CLI 模式环境记录（含分组绑定与校验）、设置模式校验。
- YSBrowser Local API 客户端：分页、环境创建/启停、proxyConfig、错误响应、顶层响应解析。
- 桌面端：`cli.go` 参数拼装（`--user-data-dir`/`--fpseed`/时区/语言/`--chrome-version`/`--platformversion`/代理/认证/标签页/附加参数、无 `--api-key`）、版本格式校验与持久化、左侧锚点跳转与滚动高亮（基础设置/指纹设置/区域与网络/高级设置）、浏览器与系统指纹区块（内核版本、设备、OS、UA 预览/换一换）、默认 WebRTC 防泄漏参数及附加参数覆盖、附加参数防覆盖校验、手动、批量和 API 启动均添加 CDP 调试参数、`DevToolsActivePort` 解析与超时、profile 目录安全创建/清理、代理出口 IP 查询（真实本地 HTTP 代理 + `Proxy-Authorization` 校验）。
- 内建 API 模式：`internal/browserapi` 单元测试（鉴权、状态、环境列表、启停参数、CDP 字段 `ws`/`http`/`cdpUrl`/`debugPort`、错误状态码、代理测试、服务关闭）；桌面端集成测试（设置卡片启停与配置持久化、自动重载启动、随机生成 Key、真实 HTTP 调用 open/close/list/status/proxies/test、共享启动参数与 UI/服务端状态同步、重复启停冲突、关闭后清理 CDP 端点）。
- 多语言：目录校验（`mygo i18n check -generated`）；桌面端 `TestLanguageSwitchChineseEnglish` 覆盖登录页/主界面/环境列表/设置/代理/分组/删除弹窗的中英文切换、验证提示与下拉选项，以及切回中文。
- MyGo native UI（`ui.Tester`）：登录注册、表单校验、设置保存与固定命令行模式（无商业版 Local API 切换）、环境多选/全选/半选/筛选后全选/批量启动/批量关闭/批量删除（确认、取消、运行中环境先关闭、服务端记录与本地 profile 清理）/取消选择、分组管理完整流程（添加/编辑/排序/复制/搜索/删除、环境绑定与移动分组、删除分组后窗口变为未分组）、代理增删、CLI 模式完整流程（新建 profile → 启动（fake 进程捕获参数）→ 出口 IP 更新 → 关闭 → 再次启动并删除）、API 模式完整流程（mock YSBrowser 服务）。

自动化测试用 fake 进程模拟启动（包含写入临时 `DevToolsActivePort`）；真实魔改版 YSbrowser 另行实测通过：API open 返回 CDP 地址，Playwright `1.66.1` `connectOverCDP` 可连接并操作页面，沿用环境代理出口 IP / 时区 / 语言，且 WebRTC 候选为空。
