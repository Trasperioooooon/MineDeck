---
title: 在 Linux 服务器上安装
description: 在 Debian 或 Ubuntu 上安装 Linux 无界面版，设置访问方式与密码，放行端口，并完成更新与卸载。
order: 15
since: v3.5.0
beta: false
featured: false
tags: ["Linux", "Debian", "Ubuntu", "systemd", "install.sh", "VPS", "云服务器", "无界面版", "minedeck setup", "SSH", "HTTPS", "SHA-256"]
updated: 2026-12-24
aliases: []
draft: false
---

自 `v3.5.0` 起，MineDeck 正式版提供 Linux 无界面版。程序作为 systemd 服务在后台运行，没有窗口，可在其他电脑上用浏览器管理。开服、建服、导入、隧道与 AI 助手等主要功能与 Windows 版相同，不同之处见 [与 Windows 版的差异](#differences)。

> [!NOTE]
> 支持基于 systemd 的 **Debian** 与 **Ubuntu**（`amd64`、`arm64`）。启用 SELinux 的 RHEL 系发行版暂不支持。各版本的实测范围见相应的 [发布说明](/releases/)。

## 下载并安装 {#install}

1. 从 [下载页](/download/#linux) 的「Linux 无界面版」一栏下载与服务器架构匹配的压缩包，上传到服务器。`uname -m` 输出 `x86_64` 时选 `amd64`，输出 `aarch64` 时选 `arm64`。[更新日志](/releases/) 中的 `v3.5.0` 正式版页面也提供这两种架构的压缩包。
2. 在压缩包所在的文件夹中核对 SHA-256（与下载页或对应版本发布页列出的值对比），解压到单独的文件夹，再运行其中的安装脚本。以下以 `amd64` 为例，`arm64` 需将文件名中的 `amd64` 换成 `arm64`：

```bash
sha256sum minedeck-linux-amd64.tar.gz
mkdir minedeck-linux
tar -xzf minedeck-linux-amd64.tar.gz -C minedeck-linux
sudo bash minedeck-linux/install.sh
```

安装脚本会创建系统用户 `minedeck` 与数据文件夹 `/var/lib/minedeck`，注册 `minedeck.service` 并设为开机自动启动，随后启动服务。

### 由安装脚本下载 {#script-download}

在空文件夹中运行以下命令，从 [GitHub 仓库](https://github.com/Trasperioooooon/MineDeck/blob/main/deploy/linux/install.sh) 单独下载安装脚本。脚本默认下载适合本机架构的最新正式版压缩包并核对 SHA-256，校验失败时中止安装。

```bash
curl -fsSLO https://raw.githubusercontent.com/Trasperioooooon/MineDeck/main/deploy/linux/install.sh
sudo bash install.sh
```

- 如需指定版本，请使用带有对应架构 Linux 压缩包的发布标签，例如 `sudo bash install.sh --version v3.5.0`。如果脚本与解压出的 `minedeck` 和 `minedeck.service` 在同一文件夹，不加 `--version` 时会直接安装该文件夹中的版本。
- 连不上 GitHub 时改用官网版本清单中的校验值，该清单只包含最新的正式版与测试版。

### 只读安装 {#readonly-bin}

安装时加上 `--readonly-bin`，程序归 root 所有，运行服务的 `minedeck` 用户无法改写。可在正式版解压后的文件夹中运行以下命令，或使用上一节单独下载的脚本。

```bash
sudo bash install.sh --readonly-bin
```

- 程序放在 `/usr/local/lib/minedeck/` 中。
- 请勿在管理页更新只读安装的程序。程序会先停止正在运行的 Minecraft 服务器，随后才拒绝更新。更新时请使用新版本压缩包中的脚本或单独下载的脚本，每次都要加上 `--readonly-bin`，否则会改回普通安装。
- 如果曾用 `v3.5.0-beta.7` 或更早测试版压缩包中的脚本做过只读安装，`sudo minedeck setup` 和 `sudo minedeck passwd` 可能提示成功却没有更改服务使用的配置。请用新版脚本按上面的命令重新安装，再运行 `sudo minedeck setup` 并重启服务。单独运行 `sudo minedeck passwd` 只能重设密码，无法补上访问方式、证书与用户协议的确认。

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

选择 `public`、没有提供自有证书、也没有配置可信反向代理时，按提示填写服务器的公网 IP 或域名，程序会生成自签证书并显示 SHA-256 指纹。浏览器首次打开时会提示证书不受信任，应先核对指纹是否一致；之后可用 `sudo minedeck tls-fingerprint` 再次查看（`v3.5.0-beta.3` 起）。仅由反向代理提供 HTTPS、程序没有启用自带的 HTTPS 时，程序不生成证书，该命令也不可用，证书请在代理上核对。

## 打开管理页 {#open}

- **`lan` 与 `public`**：在浏览器中打开 `https://<服务器地址>:27333`（`lan` 未启用 HTTPS 时为 `http://`），输入访问密码登录。通过反向代理提供 HTTPS 时，打开代理对外的地址。
- **`local`**：在自己的电脑上建立 SSH 端口转发，再打开服务器上 `sudo minedeck url` 输出的地址：

```bash
ssh -L 27333:127.0.0.1:27333 <用户名>@<服务器地址>
```

命令中的第一个端口是自己电脑上的端口，浏览器地址中的端口要与它相同；第二个端口是服务器上的本机管理端口，以 `sudo minedeck url` 输出的地址为准。

- 自己电脑上的 `27333` 端口已被占用时（例如正在运行 MineDeck），将第一个端口改为其他端口，并把输出地址中的端口改成同一个。
- 可信反向代理的地址中包含本机回环地址时，程序另开一个本机管理端口，默认为 `27334`，`minedeck url` 输出的就是它。此时两个端口都写 `27334`（`ssh -L 27334:127.0.0.1:27334 <用户名>@<服务器地址>`），再打开输出的地址。

`local` 方式下，未配置可信反向代理时只能通过 `sudo minedeck url` 输出的地址进入管理页。切换到 `lan`、`public` 或接入同机的可信反向代理后，才可用访问密码登录。

- **在 Windows 版窗口中管理**：`v3.5.0-beta.2` 起，Windows 版的 **「设置 → 云服务器」** 可以添加这台服务器，通过网址加访问密码或 SSH 通道连接。

> [!WARNING]
> `minedeck url` 输出的地址包含访问令牌。能连到服务器本机管理端口的人（包括通过 SSH 端口转发）凭该地址即拥有本机管理权限，不要转发给他人。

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
| `sudo minedeck config <选项>` | 修改监听方式、允许访问的地址、可信反向代理等设置，至少带一个选项；可用选项用 `sudo minedeck config --help` 查看 |
| `sudo minedeck tls-fingerprint` | 显示当前 HTTPS 证书的 SHA-256 指纹（仅在使用程序自带的 HTTPS 时可用） |

## 更新与卸载 {#update-uninstall}

- **更新**：在管理页的 **「设置 → 关于与其他」** 检查更新，更新后服务自动重启；也可以下载新的压缩包，重新运行其中的安装脚本。两种方式都会先保存存档并停止正在运行的 Minecraft 服务器，数据保留。管理页在更新后会自动重新加载。从 `v3.5.0-beta.7` 或更早测试版更新时，需手动刷新一次。[只读安装](#readonly-bin) 只能用安装脚本更新。
- **卸载**：运行安装脚本并加上 `--uninstall`，例如在解压时所在的文件夹中运行 `sudo bash minedeck-linux/install.sh --uninstall`。该命令只移除系统服务与程序，`/var/lib/minedeck` 中的服务器、备份与设置会保留，确认不再需要后自行删除。

## 与 Windows 版的差异 {#differences}

- 不提供音乐共享、选择文件夹窗口与打开文件夹；需要填写路径时，按输入框提示填写服务器上的路径。
- 接管已有服务器（**「新建服务器 → 接管本地服」**）时，先将服务器文件夹放入 `/var/lib/minedeck/imports`，运行 `sudo chown -R minedeck:minedeck /var/lib/minedeck/imports/<文件夹>`，再在管理页按输入框的提示填写路径。使用访问密码登录时，只能接管该文件夹中的服务器，并且会先复制一份再接管。
- 使用访问密码登录时，导入地图存档只能上传 ZIP 压缩包，不能填写服务器上的路径。
- AI 助手不能读取服务器上的其他文件。默认不能使用本机的 Ollama，AI 服务地址也不能指向本机或内网；确需使用本机地址时运行 `sudo minedeck config --allow-local-ai-url=true`。
- 每台服务器的启动脚本为 `run.sh`。
- 在服务器的 **「文件」** 页新建或重命名时，仍按 Windows 的文件名规则检查。不能用 `CON`、`NUL` 等设备名，名称不能以点或空格结尾。同一文件夹中仅大小写不同的名称视为重名，以便跨平台迁移。
- 使用访问密码登录的远程管理员在 **「设置 → 代理配置」** 中看不到 Velocity 的 `forwarding.secret` 原文。确认修改后只能整份替换，不能局部编辑。
- API Key 与隧道凭据使用数据文件夹中的主密钥文件 `secret.key` 加密保存；迁移到其他机器时需将该文件一并复制，丢失后需要重新填写。
- 服务默认在沙箱中运行，只能写入 `/var/lib/minedeck`，也无法访问 `/home`。

### 将服务器或备份放到其他磁盘 {#other-disk}

1. 创建文件夹，并将所有者改为 `minedeck` 用户：`sudo chown minedeck:minedeck /你的文件夹`。文件夹不能位于 `/home`、`/root` 或 `/tmp` 中，服务在沙箱中无法访问这些位置。
2. 运行 `sudo minedeck config --servers-dir /你的文件夹`；存放备份时使用 `--backups-dir`。该设置只影响之后新建的服务器与备份。
3. 运行 `sudo systemctl edit minedeck`，加入以下内容，再运行 `sudo systemctl restart minedeck` 重启服务：

```ini
[Service]
ReadWritePaths=/你的文件夹
```
