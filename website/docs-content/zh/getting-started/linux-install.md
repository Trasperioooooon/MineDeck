---
title: 在 Linux 服务器上安装
description: 在 Debian 或 Ubuntu 上安装 Linux 无界面版，设置访问方式与密码，放行端口，并完成更新与卸载。
order: 15
since: v3.5.0-beta.1
beta: true
featured: false
tags: ["Linux", "Debian", "Ubuntu", "systemd", "install.sh", "VPS", "云服务器", "无界面版", "minedeck setup", "SSH", "HTTPS", "SHA-256"]
updated: 2026-12-23
aliases: []
draft: false
---

Linux 无界面版作为 systemd 服务在后台运行，没有窗口，在其他电脑上用浏览器打开管理页操作。开服、建服、导入、隧道与 AI 助手等功能与 Windows 版一致。目前随 `v3.5.0` 测试版提供，正式版尚未包含。

> [!NOTE]
> 支持基于 systemd 的 **Debian** 与 **Ubuntu**（`amd64`、`arm64`）。启用 SELinux 的 RHEL 系发行版暂不支持。各测试版实际验证过的范围见对应的 [发布说明](/releases/)。

## 下载并安装 {#install}

1. 在 [下载页](/download/#linux) 下载对应架构的压缩包并上传到服务器：`uname -m` 输出 `x86_64` 时选 `amd64`，输出 `aarch64` 时选 `arm64`。
2. 解压到单独的文件夹，运行其中的安装脚本：

```bash
mkdir minedeck-linux
tar -xzf minedeck-linux-amd64.tar.gz -C minedeck-linux
cd minedeck-linux
sudo bash install.sh
```

安装脚本会创建系统用户 `minedeck` 与数据文件夹 `/var/lib/minedeck`，注册 `minedeck.service` 并设为开机自动启动，随后启动服务。

也可以让脚本直接下载指定版本。该方式会从发布页下载对应架构的压缩包并核对 SHA-256，连不上 GitHub 时改用官网版本清单中的校验值。正式版尚无 Linux 压缩包，因此需要写明测试版的版本号（以下载页显示的为准）：

```bash
sudo bash install.sh --version v3.5.0-beta.7
```

### 核对安装包 {#verify}

将以下命令的输出与下载页列出的 SHA-256 对比：

```bash
sha256sum minedeck-linux-amd64.tar.gz
```

也可以由安装脚本核对，不一致时中止安装：

```bash
sudo bash install.sh --archive minedeck-linux-amd64.tar.gz --sha256 <下载页列出的 SHA-256>
```

## 首次设置 {#setup}

```bash
sudo minedeck setup
sudo systemctl restart minedeck
```

按提示同意用户协议、选择访问方式并设置访问密码（至少 12 个字符），重启服务后生效。访问方式有三种：

| 访问方式 | 适用情况 |
| --- | --- |
| `local`（默认） | 只接受本机访问，通过 SSH 端口转发或同机的反向代理打开管理页 |
| `lan` | 在局域网或私有组网内直接打开，可选生成自签 HTTPS 证书 |
| `public` | 在公网打开，必须使用 HTTPS：自有证书、HTTPS 反向代理，或由程序生成的自签证书 |

选择 `public` 且没有提供证书时，按提示填写服务器的公网 IP 或域名，程序会生成自签证书并显示 SHA-256 指纹。浏览器首次打开时会提示证书不受信任，应先核对指纹是否一致；之后可用 `sudo minedeck tls-fingerprint` 再次查看。

## 打开管理页 {#open}

- **`lan` 与 `public`**：在浏览器中打开 `https://<服务器地址>:27333`（`lan` 未启用 HTTPS 时为 `http://`），输入访问密码登录。
- **`local`**：在自己的电脑上建立 SSH 端口转发，再打开服务器上 `sudo minedeck url` 输出的地址：

```bash
ssh -L 27333:127.0.0.1:27333 <用户名>@<服务器地址>
```

- **在 Windows 版窗口中管理**：`v3.5.0-beta.2` 起，Windows 版的 **「设置 → 云服务器」** 可以添加这台服务器，通过网址加访问密码或 SSH 通道连接。

> [!WARNING]
> `minedeck url` 输出的地址包含访问令牌，拿到该地址即拥有本机管理权限，不要转发给他人。

## 放行端口 {#firewall}

管理页默认使用 `27333/TCP`（`local` 方式无需放行），游戏服务器默认从 `25565/TCP` 起。使用系统防火墙时放行对应端口：

```bash
sudo ufw allow 27333/tcp
```

```bash
sudo firewall-cmd --permanent --add-port=27333/tcp
sudo firewall-cmd --reload
```

云服务器还需在云厂商控制台的安全组中放行相同的端口；启用远程语音时另需放行语音使用的 UDP 端口。

## 常用命令 {#commands}

| 命令 | 用途 |
| --- | --- |
| `sudo systemctl status minedeck` | 查看服务状态 |
| `sudo journalctl -u minedeck -f` | 查看实时日志 |
| `sudo minedeck passwd` | 重设访问密码，已登录的远程设备需重新登录 |
| `sudo minedeck url` | 显示本机管理地址 |
| `sudo minedeck config` | 修改监听方式、允许访问的地址、可信反向代理等设置，参数用 `--help` 查看 |
| `sudo minedeck tls-fingerprint` | 显示当前 HTTPS 证书的 SHA-256 指纹 |

## 更新与卸载 {#update-uninstall}

- **更新**：在管理页的 **「设置 → 关于与其他」** 检查更新，下载后由服务自动重启；也可以下载新的压缩包重新运行 `sudo bash install.sh`。更新会先停止服务，运行中的 Minecraft 服务器会保存并关闭，数据保留。
- **卸载**：运行 `sudo bash install.sh --uninstall`。该命令只移除系统服务与程序，`/var/lib/minedeck` 中的服务器、备份与设置会保留，确认不再需要后自行删除。

## 与 Windows 版的差异 {#differences}

- 不提供音乐共享、选择文件夹窗口与打开文件夹；需要填写路径的位置一律填写服务器上的完整路径。
- 接管已有服务器时，先将服务器文件夹放入 `/var/lib/minedeck/imports`，并确保 `minedeck` 用户可以读取，再在管理页填写 `imports/<子文件夹>`。
- 每台服务器的启动脚本为 `run.sh`。
- API Key 与隧道凭据使用数据文件夹中的主密钥文件 `secret.key` 加密保存；更换机器或丢失该文件后需要重新填写。
- 服务默认在沙箱中运行，只能写入 `/var/lib/minedeck`，也无法访问 `/home`。需要将服务器或备份放到其他磁盘时，运行 `sudo systemctl edit minedeck`，加入以下内容后重启服务：

```ini
[Service]
ReadWritePaths=/你的文件夹
```
