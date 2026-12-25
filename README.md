# FG-B 指纹浏览器管理（单机开源版）

纯 Go 桌面客户端（**MyGo native UI**）+ 本地 SQLite 单用户存储。免登录、免服务器，开箱即用；用于管理魔改版 YSbrowser 的指纹环境、代理、分组与平台账号。

> 多租户版本（租户 API + 管理后台 + 多租户客户端）在私有仓库单独维护，不在本仓库中。

## 功能

- **浏览器窗口**：命令行模式拉起魔改版 YSbrowser（`selfshore/YSbrowser` / `yuese-code/YSbrowser`，入口通常为 `YSbrowser.exe` 或 `chrome.exe`），每个环境独立 `--user-data-dir`，指纹与代理全部通过命令行参数传入。
- **分组管理**：窗口分组增删改查、排序、复制、搜索；分组窗口数实时统计；重命名同步环境分组，删除分组后环境自动变为未分组。
- **账号管理**：记录平台账号（账号类型、用户名、密码、邮箱、手机号、平台 UID、主页、2FA 密钥、恢复邮箱、备注），支持绑定到环境。
- **代理管理**：HTTP / SOCKS5 代理增删改查、粘贴 `协议://主机:端口:账号:密码` 自动解析、经代理测试出口 IP。
- **指纹设置**：`fpseed`、时区、语言、`--chrome-version`、`--platformversion`、User Agent 预览。
- **WebRTC 防泄漏**：默认附加 `--webrtc-ip-handling-policy=disable_non_proxied_udp`，可在附加启动参数中显式覆盖。
- **CDP**：启动环境自动附加 `--remote-debugging-port=0`，从 profile 的 `DevToolsActivePort` 读取调试端口。
- **内建 API 模式**：桌面端内置本机 HTTP 服务（默认 `127.0.0.1:54033`，`X-API-Key` 鉴权），可用外部脚本查看环境、启停浏览器、测试代理；配置保存在配置目录的 `builtin-api.json`。
- **多语言**：简体中文 / English，设置页切换立即生效。

## 运行

环境要求：Go 1.27+；本机有可用的魔改版 YSbrowser（或使用打包内置内核）。

```sh
go tool mygo dev     # 开发运行
go tool mygo build   # 打包到 dist/<os>-<arch>/
```

首次使用：进入「系统设置」填写 `YSbrowser.exe`（或 `chrome.exe`）路径与可选的 profiles 根目录（留空使用默认目录），点击「保存并刷新」。

## 本地数据

所有数据保存在本机配置目录的单用户 SQLite 数据库，无需登录：

```
%APPDATA%\fg-b\local.db          # 窗口、分组、代理、账号、设置（Windows）
%APPDATA%\fg-b\builtin-api.json  # 内建 API 配置与 API Key
```

- 从旧版内嵌多租户本地模式升级时，首次启动会自动把 `local.db` 迁移为单用户 schema，保留本地账号数据。
- 浏览器 profile 目录由设置项 `Profiles 根目录` 决定，留空时使用默认 profiles 目录。

## 目录结构

```
main.go, app.go, view.go, cli.go            桌面端 UI 与浏览器进程管理
localbackend.go                             单用户本地 SQLite 数据层
browser_runtime.go, builtin_api.go          内建 API 服务与共享启停核心
proxyrelay.go, cdprelay.go                  代理中继与 CDP 转发
internal/browserapi/                        内建本机 API 服务端
internal/ys/                                命令行模式启动器（含历史 Local API 客户端）
internal/apitypes/                          前后端共享 JSON 类型
locales/                                    多语言目录与生成的 catalog
```

## 构建与测试

```sh
go test ./...
go vet ./...
go tool mygo i18n check -generated
```

Windows 打包产物位于 `dist/windows-amd64/`；`mygo.json` 的 `resources` 会把 `YSbrowser/Chrome-bin` 打进安装包，程序启动时若未配置 YSbrowser 路径会自动使用内置的 `Chrome-bin/YSbrowser.exe`。
