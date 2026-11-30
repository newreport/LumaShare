#!/usr/bin/env python3
"""End-to-end smoke test for a running LumaShare instance."""

from __future__ import annotations

import argparse
import base64
import io
import json
import os
import secrets
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass

try:
    import smbclient
except ImportError as exc:
    raise SystemExit(
        "缺少 smbclient。请设置 PYTHONPATH=E:\\AICache\\SMB\\.tools\\pydeps"
    ) from exc


@dataclass
class Target:
    state: dict
    settings: dict
    auth_header: str
    http: dict
    webdav: dict
    ftp: dict
    smb: dict


class SmokeError(RuntimeError):
    pass


def request(
    url: str,
    *,
    method: str = "GET",
    body: bytes | None = None,
    headers: dict[str, str] | None = None,
    allow_error: bool = False,
) -> tuple[int, dict[str, str], bytes]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=20) as response:
            return response.status, dict(response.headers), response.read()
    except urllib.error.HTTPError as exc:
        payload = exc.read()
        if allow_error:
            return exc.code, dict(exc.headers), payload
        raise SmokeError(f"{method} {url} 返回 {exc.code}: {payload[:300]!r}") from exc


def state_url(admin: str) -> str:
    return admin.rstrip("/") + "/api/state"


def load_target(admin: str) -> Target:
    status, _, raw = request(state_url(admin))
    if status != 200:
        raise SmokeError(f"无法读取管理状态: HTTP {status}")
    state = json.loads(raw)
    settings = state["settings"]
    token = base64.b64encode(
        f"{settings['username']}:{settings['password']}".encode()
    ).decode()
    protocols = {p["name"]: p for p in state["protocols"]}
    for name in ("http", "webdav", "ftp", "smb"):
        proto = protocols.get(name)
        if not proto:
            raise SmokeError(f"缺少 {name} 协议状态")
        if not proto["running"]:
            detail = f": {proto.get('error')}" if proto.get("error") else ""
            raise SmokeError(f"{name} 未运行{detail}")
    return Target(
        state=state,
        settings=settings,
        auth_header=f"Basic {token}",
        http=protocols["http"],
        webdav=protocols["webdav"],
        ftp=protocols["ftp"],
        smb=protocols["smb"],
    )


def check_http(target: Target, prefix: str) -> None:
    base = f"http://127.0.0.1:{target.http['port']}"
    status, _, _ = request(base + "/", allow_error=True)
    if status != 401:
        raise SmokeError(f"HTTP 未认证请求应返回 401，实际为 {status}")

    auth = {"Authorization": target.auth_header}
    status, _, raw = request(base + "/__api/info", headers=auth)
    info = json.loads(raw)
    if status != 200 or info.get("name") != "LumaShare":
        raise SmokeError("HTTP 门户信息接口异常")

    status, _, raw = request(
        base + "/__api/mkdir",
        method="POST",
        body=json.dumps({"path": "", "name": prefix}).encode(),
        headers={**auth, "Content-Type": "application/json", "X-Luma-File": "1"},
    )
    if status != 200:
        raise SmokeError(f"HTTP 新建目录失败: HTTP {status}")

    content = ("LumaShare HTTP smoke " + secrets.token_hex(12)).encode()
    boundary = "----LumaShare" + secrets.token_hex(12)
    multipart = (
        f"--{boundary}\r\n"
        'Content-Disposition: form-data; name="file"; filename="http-original.txt"\r\n'
        "Content-Type: text/plain\r\n\r\n"
    ).encode() + content + f"\r\n--{boundary}--\r\n".encode()
    status, _, raw = request(
        base + f"/__api/upload?path={urllib.parse.quote(prefix)}",
        method="POST",
        body=multipart,
        headers={
            **auth,
            "Content-Type": f"multipart/form-data; boundary={boundary}",
            "X-Luma-File": "1",
        },
    )
    uploaded = json.loads(raw)
    if status != 200 or uploaded.get("files") != ["http-original.txt"]:
        raise SmokeError(f"HTTP 上传失败: {uploaded}")

    status, _, raw = request(
        base + f"/__api/list?path={urllib.parse.quote(prefix)}", headers=auth
    )
    names = {entry["name"] for entry in json.loads(raw)["entries"]}
    if status != 200 or "http-original.txt" not in names:
        raise SmokeError("HTTP 上传后未在目录中找到文件")

    _, _, downloaded = request(
        base + f"/download/{urllib.parse.quote(prefix)}/http-original.txt",
        headers=auth,
    )
    if downloaded != content:
        raise SmokeError("HTTP 下载内容不一致")

    status, _, _ = request(
        base + "/__api/rename",
        method="POST",
        body=json.dumps(
            {
                "path": prefix,
                "from": "http-original.txt",
                "to": "http-renamed.txt",
            }
        ).encode(),
        headers={**auth, "Content-Type": "application/json", "X-Luma-File": "1"},
    )
    if status != 200:
        raise SmokeError("HTTP 重命名失败")

    _, _, raw = request(
        base + f"/raw/{urllib.parse.quote(prefix)}/http-renamed.txt", headers=auth
    )
    if raw != content:
        raise SmokeError("HTTP 在线读取内容不一致")


def check_webdav(target: Target, prefix: str) -> None:
    base = f"http://127.0.0.1:{target.webdav['port']}"
    auth = {"Authorization": target.auth_header}

    status, _, _ = request(base + "/", method="PROPFIND", headers=auth, allow_error=True)
    if status != 207:
        raise SmokeError(f"WebDAV PROPFIND 应返回 207，实际为 {status}")

    content = ("LumaShare WebDAV smoke " + secrets.token_hex(12)).encode()
    url = f"{base}/{urllib.parse.quote(prefix)}/dav-original.txt"
    status, _, _ = request(
        url,
        method="PUT",
        body=content,
        headers={**auth, "Content-Type": "text/plain"},
        allow_error=True,
    )
    if status not in (200, 201, 204):
        raise SmokeError(f"WebDAV PUT 失败: HTTP {status}")

    _, _, raw = request(url, headers=auth)
    if raw != content:
        raise SmokeError("WebDAV 读取内容不一致")

    destination = f"{base}/{urllib.parse.quote(prefix)}/dav-renamed.txt"
    status, _, _ = request(
        url,
        method="MOVE",
        headers={**auth, "Destination": destination, "Overwrite": "F"},
        allow_error=True,
    )
    if status not in (200, 201, 204):
        raise SmokeError(f"WebDAV MOVE 失败: HTTP {status}")

    _, _, raw = request(destination, headers=auth)
    if raw != content:
        raise SmokeError("WebDAV 重命名后读取内容不一致")

    status, _, _ = request(destination, method="DELETE", headers=auth, allow_error=True)
    if status not in (200, 204):
        raise SmokeError(f"WebDAV DELETE 失败: HTTP {status}")


def check_ftp(target: Target, prefix: str) -> None:
    from ftplib import FTP

    ftp = FTP()
    ftp.encoding = "utf-8"
    ftp.connect("127.0.0.1", target.ftp["port"], timeout=20)
    try:
        ftp.login(target.settings["username"], target.settings["password"])
        ftp.cwd(prefix)
        content = ("LumaShare FTP smoke " + secrets.token_hex(12)).encode()
        ftp.storbinary("STOR ftp-original.txt", io.BytesIO(content))
        if "ftp-original.txt" not in ftp.nlst():
            raise SmokeError("FTP 上传后未找到文件")
        received = bytearray()
        ftp.retrbinary("RETR ftp-original.txt", received.extend)
        if bytes(received) != content:
            raise SmokeError("FTP 下载内容不一致")
        ftp.rename("ftp-original.txt", "ftp-renamed.txt")
        if "ftp-renamed.txt" not in ftp.nlst():
            raise SmokeError("FTP 重命名失败")
        ftp.delete("ftp-renamed.txt")
    finally:
        try:
            ftp.quit()
        except Exception:
            ftp.close()


def check_smb(target: Target, prefix: str) -> None:
    settings = target.settings
    port = target.smb["port"]
    server = "127.0.0.1"
    share = rf"\\{server}\{settings['smbShare']}"
    smbclient.register_session(
        server,
        username=settings["username"],
        password=settings["password"],
        port=port,
        encrypt=False,
        require_signing=False,
    )
    smb_dir = share + "\\" + prefix + "\\smb-dir"
    try:
        if prefix not in smbclient.listdir(share, port=port):
            raise SmokeError("SMB 未列出 HTTP 创建的目录")
        smbclient.mkdir(smb_dir, port=port)
        content = ("LumaShare SMB smoke " + secrets.token_hex(12)).encode()
        original = smb_dir + "\\smb-original.txt"
        with smbclient.open_file(original, mode="wb", port=port) as handle:
            handle.write(content)
        with smbclient.open_file(original, mode="rb", port=port) as handle:
            if handle.read() != content:
                raise SmokeError("SMB 写入后读取内容不一致")
        renamed = smb_dir + "\\smb-renamed.txt"
        smbclient.rename(original, renamed, port=port)
        if smbclient.listdir(smb_dir, port=port) != ["smb-renamed.txt"]:
            raise SmokeError("SMB 重命名失败")
        smbclient.remove(renamed, port=port)
        smbclient.rmdir(smb_dir, port=port)
    finally:
        smbclient.reset_connection_cache()

    wrong_password = "wrong-" + secrets.token_hex(12)
    try:
        smbclient.register_session(
            server,
            username=settings["username"],
            password=wrong_password,
            port=port,
            encrypt=False,
            require_signing=False,
        )
        smbclient.listdir(share, port=port)
    except Exception:
        pass
    else:
        raise SmokeError("SMB 错误密码竟被接受")
    finally:
        smbclient.reset_connection_cache()


def cleanup(target: Target, prefix: str) -> None:
    base = f"http://127.0.0.1:{target.http['port']}"
    request(
        base + "/__api/delete",
        method="POST",
        body=json.dumps({"path": "", "names": [prefix]}).encode(),
        headers={
            "Authorization": target.auth_header,
            "Content-Type": "application/json",
            "X-Luma-File": "1",
        },
        allow_error=True,
    )


def main() -> int:
    parser = argparse.ArgumentParser(description="LumaShare 全协议冒烟测试")
    parser.add_argument("--admin", default="http://127.0.0.1:7788")
    args = parser.parse_args()

    target = load_target(args.admin)
    prefix = f"luma-smoke-{time.strftime('%Y%m%d-%H%M%S')}-{secrets.token_hex(3)}"
    print(
        f"LumaShare {target.state['version']} | {target.state['primaryIP']} | {prefix}",
        flush=True,
    )
    failures: list[str] = []
    steps = [
        ("HTTP", lambda: check_http(target, prefix)),
        ("WebDAV", lambda: check_webdav(target, prefix)),
        ("FTP", lambda: check_ftp(target, prefix)),
        ("SMB", lambda: check_smb(target, prefix)),
    ]
    try:
        for label, step in steps:
            try:
                step()
                print(f"[PASS] {label}", flush=True)
            except Exception as exc:
                failures.append(f"{label}: {exc}")
                print(f"[FAIL] {label}: {exc}", file=sys.stderr, flush=True)
    finally:
        cleanup(target, prefix)

    if failures:
        print("\n失败项:", file=sys.stderr)
        for failure in failures:
            print(f"- {failure}", file=sys.stderr)
        return 1
    print("ALL_PROTOCOLS_OK", flush=True)
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except KeyboardInterrupt:
        raise SystemExit(130)
