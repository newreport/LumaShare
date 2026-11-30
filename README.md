# LumaShare · 光屿

[![Release](https://github.com/newreport/LumaShare/actions/workflows/release.yml/badge.svg)](https://github.com/newreport/LumaShare/actions/workflows/release.yml)
[![Docker Pulls](https://img.shields.io/docker/pulls/newreport/lumashare)](https://hub.docker.com/r/newreport/lumashare)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

LumaShare 是一个本机优先的局域网文件共享中枢。它把同一个文件夹通过
**HTTP、WebDAV、FTP、SMB** 四种协议暴露给局域网，并提供只在本机可访问的图形化管理台。

![LumaShare 管理台](docs/admin-preview.png)

- 当前版本：`1.0.0`
- 管理台：`http://127.0.0.1:7788/`（仅回环地址）
- 发布平台：Windows、Linux、macOS，均提供 `amd64` 与 `arm64`
- 运行时：Go 单进程管理端 + 内置 goshs 协议引擎
- 许可证：MIT

## 功能

- 四种协议可以独立启动、停止和重启。
- 每个协议可单独修改端口；端口被占用时可自动向后寻找可用端口。
- HTTP、WebDAV、FTP 和 SMB 使用同一组用户名与密码。
- HTTP 文件门户支持浏览、搜索、上传、下载、在线读取、新建文件夹、重命名和删除。
- 支持只读、仅上传、禁止删除和随应用启动等策略。
- 管理台只监听 `127.0.0.1`，并使用 CSRF 请求头校验。
- 应用退出或异常结束时，自动清理协议引擎子进程。
- GitHub Actions 在推送版本标签后自动构建并发布六个平台的压缩包。

## 下载与启动

从 [GitHub Releases](https://github.com/newreport/LumaShare/releases/latest) 下载对应平台的文件：

| 平台 | 文件后缀 | 架构 |
| --- | --- | --- |
| Windows | `windows-amd64.zip` | Intel / AMD 64 位 |
| Windows | `windows-arm64.zip` | ARM64 |
| Linux | `linux-amd64.tar.gz` | x86-64 |
| Linux | `linux-arm64.tar.gz` | ARM64 |
| macOS | `darwin-amd64.tar.gz` | Intel |
| macOS | `darwin-arm64.tar.gz` | Apple Silicon |

### Windows

解压后双击 `Start-LumaShare.cmd`。也可以在命令行运行：

```powershell
.\LumaShare.exe
```

停止服务可在管理台点击电源按钮，运行 `Stop-LumaShare.cmd`，或执行
`.\LumaShare.exe -stop`。

首次部署如需允许局域网设备访问，请右键运行 `firewall.ps1` 并按提示完成一次管理员授权。
端口变化后不需要重新添加规则。

### Linux / macOS

```bash
tar -xzf LumaShare-1.0.0-linux-amd64.tar.gz
cd LumaShare-1.0.0-linux-amd64
./Start-LumaShare.sh
```

停止服务：

```bash
./Stop-LumaShare.sh
```

Linux 需要 `xdg-open` 才能自动打开浏览器；服务本身不依赖桌面环境。macOS 首次启动
未签名程序时，可在 Finder 中右键应用选择“打开”，或执行：

```bash
xattr -dr com.apple.quarantine lumashare bin/goshs
```

## Docker 部署

多架构镜像发布在 Docker Hub：

```bash
docker pull newreport/lumashare:latest
```

镜像支持 `linux/amd64` 与 `linux/arm64`。容器内由同一个 LumaShare 进程管理 HTTP、
WebDAV、FTP 和 SMB，因此只需要一个容器；管理台在主机的发布端口仅绑定
`127.0.0.1`，不会暴露给局域网。

### Docker Compose

1. 复制环境变量模板：

   ```bash
   cp .env.example .env
   ```

   Windows PowerShell：

   ```powershell
   Copy-Item .env.example .env
   ```

2. 编辑 `.env`，至少设置以下两项：

   ```dotenv
   SHARE_PATH=M:/SharedFile
   LUMASHARE_PUBLIC_IP=192.168.1.20
   ```

   `SHARE_PATH` 是 Docker 主机上的共享目录，Windows 路径请使用正斜杠。
   `LUMASHARE_PUBLIC_IP` 必须填写 Docker 主机的局域网 IPv4 地址，用于管理台
   展示正确的访问地址以及 FTP 被动模式返回正确的服务器地址。

3. 启动：

   ```bash
   docker compose pull
   docker compose up -d
   ```

4. 打开管理台 `http://127.0.0.1:7788/`。首次启动会在容器日志中打印随机密码，
   同时保存在数据卷的 `/app/data/initial-password.txt`：

   ```bash
   docker compose logs lumashare
   docker compose exec lumashare cat /app/data/initial-password.txt
   ```

   也可以在 `.env` 中设置 `LUMASHARE_PASSWORD` 和 `LUMASHARE_USERNAME` 来指定
   固定凭据。配置与运行状态保存在 `lumashare-data` 数据卷中。

### 端口与防火墙

默认发布端口为 HTTP `8088`、WebDAV `8089`、FTP `2121`、SMB `1445`，FTP
被动端口范围为 `30000-30009`。如端口冲突，修改 `.env` 中对应的 `*_PORT` 后重新
创建容器：

```bash
docker compose up -d --force-recreate
```

Compose 会把相同的端口同时用于容器内部和主机映射，避免管理台展示的端口与实际
映射不一致。局域网访问时，需要在 Docker 主机防火墙放行上述 TCP 端口以及 FTP
被动端口范围。SMB 客户端仍需支持自定义端口，Windows 文件资源管理器不能直接
指定 `1445`。

停止并删除容器（保留数据卷）：

```bash
docker compose down
```

如需从源码构建镜像：

```bash
docker build -t newreport/lumashare:local .
```

Docker 镜像发布由 `.github/workflows/docker.yml` 完成。推送到 `main` 会发布
`main` 与 `latest` 标签；推送形如 `v1.0.0` 的标签会发布语义化版本标签。

## 访问方式

默认端口如下，实际端口以管理台显示为准。

| 协议 | 默认端口 | 地址示例 | 说明 |
| --- | ---: | --- | --- |
| HTTP | 8088 | `http://10.31.100.38:8088/` | 浏览器文件门户 |
| WebDAV | 8089 | `http://10.31.100.38:8089/` | Finder、RaiDrive、WinSCP、rclone 等 |
| FTP | 2121 | `ftp://10.31.100.38:2121/` | FileZilla、WinSCP 等 |
| SMB | 1445 | `\\10.31.100.38\LumaShare` | 需要客户端支持自定义 SMB 端口 |

WebDAV 可以在 RaiDrive、WinSCP、macOS Finder 或 rclone 中按 HTTP/WebDAV 地址挂载，
并使用管理台显示的同一组凭据。

FTP 建议使用 FileZilla 或 WinSCP。浏览器通常只能浏览 FTP，不能可靠上传。

系统自带的 SMB 服务通常已经占用标准端口 `445`，因此 LumaShare 默认使用 `1445`。
Windows 文件资源管理器不支持给 SMB 指定端口；需要使用支持自定义端口的客户端。例如：

```bash
smbclient //10.31.100.38/LumaShare -p 1445 -U luma
```

## 配置与数据

首次运行时默认共享目录为：

- Windows：存在 `M:` 盘时使用 `M:\SharedFile`，否则使用 `%USERPROFILE%\LumaShare`；
- Linux / macOS：`~/LumaShare`。

应用会在首次启动时创建默认目录。配置和日志保存在程序所在目录：

```text
data/config.json       配置
data/runtime.json      运行时状态
data/logs/             管理端与各协议日志
bin/goshs              协议引擎
```

修改端口后如局域网设备仍无法访问，请检查系统防火墙。Windows 可直接运行
`firewall.ps1`；Linux 请按发行版方式放行对应 TCP 端口；macOS 请在“系统设置 →
网络 → 防火墙”中允许 `lumashare` 与 `goshs` 接收传入连接。

## 安全说明

- 管理台只允许本机回环地址访问。
- HTTP、WebDAV 和 FTP 是明文协议，密码不会加密传输。只应在可信局域网或 VPN 内使用，
  不要直接暴露到公网。
- SMB 登录密码会通过 NTLM 挑战响应验证；本构建已移除上游 goshs 的登录哈希记录和
  口令破解输出，不会把登录哈希写入日志。
- 共享根目录做了路径穿越与符号链接边界检查。HTTP 上传使用临时文件后原子改名。
- 建议保留访问保护，并使用足够长的随机密码。管理台支持一键重新生成密码。

## 从源码构建

需要 Go 1.27 或更新版本。协议引擎源码位于 `third_party/goshs`，因此构建时需要联网
下载其 Go 模块依赖；运行时不需要联网。

### Windows

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

构建后立即启动：

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Restart
```

### Linux / macOS

```bash
mkdir -p bin
(cd third_party/goshs && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../../bin/goshs .)
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o lumashare .
```

如需注入版本号：

```bash
CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -X main.appVersion=1.0.0" \
  -o lumashare .
```

## GitHub Actions 发布

发布流程定义在 `.github/workflows/release.yml`。推送形如 `v1.0.0` 的标签后，Actions
会自动：

1. 为 Windows、Linux、macOS 分别构建 `amd64` 和 `arm64` 版本；
2. 打包管理端、协议引擎、README、MIT 许可证和第三方声明；
3. 为 Windows 附带启动/停止脚本与防火墙脚本；
4. 为 Linux/macOS 附加启动/停止脚本并保留可执行权限；
5. 生成 `SHA256SUMS.txt` 并创建 GitHub Release。

发布新版本：

```bash
git tag v1.0.0
git push origin v1.0.0
```

也可以在 Actions 页面手动运行 `Release` 工作流，仅生成可下载的构建产物，不创建正式 Release。

## 测试

Windows 全协议烟雾测试需要先启动 LumaShare，然后执行：

```powershell
powershell -ExecutionPolicy Bypass -File .\tests\run-smoke.ps1
```

测试会在共享根目录创建唯一临时目录，覆盖 HTTP 未认证拒绝、上传、下载、在线读取、
重命名，以及 WebDAV、FTP、SMB 的读写和删改流程，结束后自动清理临时文件。

## 项目结构

```text
main.go / admin_server.go / manager.go   管理端、管理 API 与协议编排
config.go                               配置与默认值
file_server.go                          内置 HTTP 文件门户
web/                                    管理台与文件门户前端
third_party/goshs/                      WebDAV / FTP / SMB 协议引擎源码
tests/                                  全协议端到端测试
build.ps1                               本机构建脚本
Dockerfile / compose.yaml               Docker 镜像与单容器部署
.github/workflows/docker.yml            Docker Hub 多架构发布工作流
.github/workflows/release.yml           多平台发布工作流
```

第三方来源与许可信息见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)，对引擎的本地
修改见 [docs/ENGINE_PATCHES.md](docs/ENGINE_PATCHES.md)。

## 许可证

本项目使用 [MIT License](LICENSE)。Copyright (c) 2026 LumaShare contributors。
