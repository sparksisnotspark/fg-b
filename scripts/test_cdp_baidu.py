#!/usr/bin/env python3
"""Open a built-in-API environment, connect over CDP, load baidu.com and screenshot.

Usage:
  python scripts/test_cdp_baidu.py
  python scripts/test_cdp_baidu.py --env-id 1 --output baidu.png --keep-open
"""

import argparse
import json
import os
import socket
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright


def load_config():
    candidates = []
    appdata = os.environ.get("APPDATA")
    if appdata:
        candidates.append(os.path.join(appdata, "fg-b", "builtin-api.json"))
    home = os.path.expanduser("~")
    candidates.append(os.path.join(home, ".config", "fg-b", "builtin-api.json"))
    candidates.append(os.path.join(home, "AppData", "Roaming", "fg-b", "builtin-api.json"))
    for path in candidates:
        if os.path.isfile(path):
            with open(path, "r", encoding="utf-8") as f:
                return json.load(f)
    raise SystemExit("找不到 builtin-api.json，请先登录/运行桌面端，或用 --api-url/--api-key 指定")


class BuiltinAPI:
    def __init__(self, base_url, api_key):
        self.base_url = base_url.rstrip("/")
        self.api_key = api_key

    def request(self, method, path, body=None, timeout=60):
        data = None if body is None else json.dumps(body).encode("utf-8")
        req = urllib.request.Request(
            self.base_url + path,
            data=data,
            method=method,
            headers={
                "X-API-Key": self.api_key,
                "Content-Type": "application/json",
            },
        )
        # 内建 API 都是本机/局域网/远程主机直连，不走系统 HTTP 代理。
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        try:
            with opener.open(req, timeout=timeout) as resp:
                raw = resp.read()
                return json.loads(raw) if raw else {}
        except urllib.error.HTTPError as e:
            raw = e.read().decode("utf-8", "replace")
            raise RuntimeError(f"{method} {path} -> HTTP {e.code}: {raw}") from e

    def environments(self):
        return self.request("GET", "/api/environments").get("environments", [])

    def open(self, env_id, request_host=None):
        body = {"environmentId": env_id}
        if request_host:
            body["requestHost"] = request_host
        return self.request("POST", "/api/browser/open", body, timeout=120)

    def close(self, env_id):
        return self.request("POST", f"/api/browser/close/{env_id}", {}, timeout=60)


def pick_environment(envs, env_id):
    if env_id is not None:
        for env in envs:
            if int(env["id"]) == env_id:
                return env
        raise SystemExit(f"环境 {env_id} 不存在，可用环境: {[e['id'] for e in envs]}")
    if not envs:
        raise SystemExit("没有可用的命令行模式环境，请先在桌面端创建环境")
    return envs[0]


def check_tcp(ws_url):
    parsed = urllib.parse.urlparse(ws_url)
    host = parsed.hostname or "127.0.0.1"
    port = parsed.port or 80
    try:
        with socket.create_connection((host, port), timeout=5):
            pass
    except OSError as e:
        raise SystemExit(
            f"CDP 端口不可达 {host}:{port}: {e}\n"
            "远程测试时需确认系统防火墙/云安全组放行该随机端口；"
            "或者把脚本放到浏览器所在机器上本地运行。"
        )


def main():
    parser = argparse.ArgumentParser(description="通过内建 API + CDP 打开百度并截图")
    parser.add_argument("--api-url", help="覆盖内建 API 地址，例如 http://127.0.0.1:54033")
    parser.add_argument("--api-key", help="覆盖 API Key（也可用环境变量 FGB_API_KEY）")
    parser.add_argument("--env-id", type=int, help="指定环境 ID，默认第一个环境")
    parser.add_argument("--url", default="https://www.baidu.com", help="要打开的网址")
    parser.add_argument("--output", default="baidu.png", help="截图保存路径")
    parser.add_argument("--keep-open", action="store_true", help="截图后不关闭浏览器")
    args = parser.parse_args()

    cfg = {}
    if not args.api_url or not args.api_key:
        cfg = load_config()
    port = cfg.get("port", 54033)
    host = cfg.get("host", "127.0.0.1")
    if host in ("0.0.0.0", "::", "[::]"):
        host = "127.0.0.1"
    base_url = args.api_url or f"http://{host}:{port}"
    api_key = args.api_key or os.environ.get("FGB_API_KEY") or cfg.get("apiKey")
    if not api_key:
        raise SystemExit("缺少 API Key")

    api = BuiltinAPI(base_url, api_key)
    env = pick_environment(api.environments(), args.env_id)
    env_id = int(env["id"])
    print(f"使用环境: id={env_id} profile={env.get('profileName')}")

    # 清理可能残留的运行状态，保证本次拿到一个新的 CDP 地址。
    if env.get("running"):
        try:
            api.close(env_id)
            time.sleep(1)
        except RuntimeError as e:
            print(f"关闭旧实例失败（忽略）: {e}")

    opened = False
    try:
        info = api.open(env_id)
        opened = True
        ws = info.get("cdpUrl") or info.get("ws")
        if not ws:
            raise SystemExit(f"open 响应没有 CDP 地址: {info}")
        print(f"浏览器已启动，CDP: {ws}")
        check_tcp(ws)

        # 连接远端/本机 CDP 时不要被本机 HTTP 代理劫持。
        for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
            os.environ.pop(key, None)
        with sync_playwright() as p:
            browser = p.chromium.connect_over_cdp(ws, timeout=60000)
            context = browser.contexts[0] if browser.contexts else browser.new_context()
            page = context.new_page()
            page.goto(args.url, wait_until="domcontentloaded", timeout=60000)
            page.wait_for_timeout(2000)
            output = os.path.abspath(args.output)
            page.screenshot(path=output, full_page=False)
            print(f"标题: {page.title()}")
            print(f"当前地址: {page.url}")
            print(f"截图已保存: {output}")
    finally:
        if opened and not args.keep_open:
            try:
                api.close(env_id)
                print("浏览器已关闭")
            except RuntimeError as e:
                print(f"关闭浏览器失败: {e}", file=sys.stderr)


if __name__ == "__main__":
    main()
