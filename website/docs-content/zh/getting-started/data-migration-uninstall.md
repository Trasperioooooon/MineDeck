---
title: 数据位置、搬家与卸载
description: 了解 MineDeck 绿色自包含文件夹结构、DPAPI 凭据加密限制、更改存放位置与彻底卸载步骤。
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["数据位置", "文件夹结构", "搬家", "迁移", "卸载", "secrets.json", "runtimes", "DPAPI", "AppData"]
updated: 2026-12-24
aliases: []
draft: false
---

MineDeck 的 Windows 版采用自包含（Portable）结构：**核心数据保存在 `MineDeck.exe` 所在文件夹下**，不改动系统 Java 环境变量，也不向注册表写入核心数据。Linux 版的数据位置与卸载步骤见 [在 Linux 服务器上安装](./linux-install.md#update-uninstall)。

## 默认数据文件夹结构 {#folders}

将 `MineDeck.exe` 放在 `D:\Games\MineDeck\` 时，同一文件夹下会生成以下内容：

| 文件夹 / 文件 | 用途 | 搬家 / 删除说明 |
| --- | --- | --- |
| `servers\` | 默认新建的各台服务器文件夹 | 可通过全局设置改放到其他磁盘。 |
| `backups\` | 世界存档备份文件（`.zip`） | 独立存放，删除服务器后备份仍保留。 |
| `runtimes\` | MineDeck 下载的便携 Java 与 `frpc` 客户端 | 不要手动删除，否则使用便携 Java 的服务器无法启动。 |
| `cache\` | 核心安装包下载缓存与工具箱临时产物（`cache\toolbox\`） | 无后台任务运行时可清理。 |
| `logs\` | 运行日志与操作记录（`logs\ops\`） | 排查报错或核对历史操作时使用。 |
| `data\` | 待装清单临时本地文件与 MCP 运行时状态 | 随主文件夹保留。 |
| `config.json` | 全局设置、更新渠道、额外存储根、接管服务器登记、已信任下载域名 | 重要配置文件，搬家时一并带走。 |
| `secrets.json` | CurseForge API Key、OpenFrp/樱花账户凭据、AI API Key、MCP 令牌 | 使用 Windows DPAPI 按当前电脑及当前 Windows 用户加密。 |
| `tunnels.json` | 已添加的隧道配置与加密后的自定义/平台隧道凭据 | 加密凭据同样关联当前电脑及当前 Windows 用户。 |

除程序所在文件夹外，仅有两处系统位置会涉及 MineDeck 数据：

- `%LocalAppData%\MineDeck`：WebView2 窗口缓存与当前设备的界面外观偏好。
- Windows 注册表当前用户启动项 `HKCU\...\Run`：仅在开启 **「设置 → 关于与其他」** 中的 **「开机自动启动 MineDeck」** 时写入，不需要管理员权限。

## 更改默认存放位置 {#change-roots}

如需将后续新建的服务器或新备份存到其他盘符：

1. 在主机端进入 **「设置 → 存储位置」**（仅限主机本机修改，局域网设备不可更改）。
2. 点击 **「服务器存放文件夹」** 或 **「备份存放文件夹」** 的路径框，选择新位置；路径框右侧的按钮可恢复默认文件夹。

> [!SHOT]
> 要拍什么：「设置 → 存储位置」整页（展示服务器存放文件夹、备份存放文件夹、程序数据文件夹及「打开」「更改…」按钮和保留份数设置）
> 建议尺寸：1200×760

> [!NOTE]
> 修改存放位置立即生效，仅对之后新建的服务器与新生成的备份起作用；已有服务器与旧备份留在原位置照常使用，程序会自动扫描旧根位置。

## 整套搬家与换电脑 {#migration}

将 MineDeck 迁移到其他磁盘或另一台 Windows 电脑按以下步骤操作：

1. 停止所有运行中的服务器并点击 **「退出 MineDeck」**。
2. 整套搬家请将包含 `MineDeck.exe`、`servers`、`backups`、`runtimes`、`config.json` 的整个主文件夹完整拷贝到目标位置；若仅迁移单台服务器，也可通过 [接管已有服务器与交接包](../server-setup/adopt-and-handover.md) 导出 `.mdpack`。
3. **路径变化后核对 Java**：选用 MineDeck 便携 Java 的服务器在配置中记录了绝对路径，若盘符或文件夹路径改变，启动时页头会提示找不到 Java，打开对应服务器的 **「设置 → 启动与内存」** 重新选择一次即可。
4. **换电脑或换 Windows 用户后重填凭据**：`secrets.json` 与 `tunnels.json` 基于当前电脑及当前 Windows 用户的 DPAPI 钥匙加密，迁移到新电脑或新系统用户后无法自动解密。启动后按界面提示重新填写 **OpenFrp / 樱花平台账户、自定义隧道凭据、CurseForge API Key、AI 服务商 API Key**，并在 **「设置 → AI（可选）→ 外部 AI 工具」** 点击 **「重置令牌」**。

## 彻底卸载 MineDeck {#uninstall}

1. 若开启过开机自启，先进入 **「设置 → 关于与其他」** 关闭 **「开机自动启动 MineDeck」**，清理注册表启动项。
2. 停止所有服务器并点击左下角 **「退出 MineDeck」**。
3. 删除 `MineDeck.exe` 所在的整个文件夹。
4. 打开 `%LocalAppData%\MineDeck`，存在时一并删除。
5. 若曾在 **「设置 → 存储位置」** 将服务器或备份放到过其他盘符，或在别处接管过服务器，确认无需保留后手动删除。
