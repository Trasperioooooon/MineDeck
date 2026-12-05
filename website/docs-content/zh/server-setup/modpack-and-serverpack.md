---
title: 导入整合包与现成服务端
description: 导入 Modrinth（.mrpack）、CurseForge（.zip）或作者打包的现成服务端压缩包，并逐个处理「没装上的文件」。
order: 30
since: v3.1.0
beta: false
featured: false
tags: ["整合包", "mrpack", "CurseForge", "Server Pack", "现成服务端", "没装上的文件", "待决文件", "CurseForge Key", "trustedHosts"]
updated: 2026-11-18
aliases: []
draft: false
---

通过左侧栏 **「新建服务器 → 导入整合包」** 可导入 Modrinth（`.mrpack`）、CurseForge（`.zip`）与现成服务端压缩包（`.zip`），单个上传文件上限为 **4 GiB**。

- **Modrinth 整合包（`.mrpack`）**：自动识别核心、游戏版本并下载服务端文件，仅客户端使用的模组会自动跳过并在结果中列出。
- **CurseForge 整合包（`.zip`）**：支持清单位于压缩包最外层或外层包名文件夹内（`整合包名/manifest.json`，最多识别三层单一套嵌），按类别分别写入 `mods`、`resourcepacks`、`shaderpacks` 与 `datapacks`。
- **现成服务端压缩包（`.zip`）**：无整合包清单但已包含 `mods`、`plugins`、`server.properties` 或服务端 jar 的整套包（同样支持套层，会剔除 `__MACOSX` 等系统夹带文件）。

> [!WARNING]
> **客户端整合包与服务端 Server Pack 区别**：CurseForge 上许多 `.zip` 为玩家客户端打包，内含小地图、光影菜单等仅客户端模组。导入时不会提前剔除它们；若启动崩溃，控制台会由 [报错横幅](../troubleshooting/error-banner-index.md#client-only) 指明文件，停服后在 **「模组」** 标签点击 **「停用」**。大型整合包优先下载作者提供的 **Server Pack**。

## 导入流程与 CurseForge API Key {#import-flow}

1. 进入 **「新建服务器 → 导入整合包」**，选择本地 `.mrpack` 或 `.zip` 文件。
2. 填写 **名称**、**端口**、**最大内存** 与 **存放位置**；若本地存有整合包附带的额外文件，可在 **「本地来源文件夹（可选）」** 指定文件夹优先匹配。
3. 按需确认开关并勾选同意 Minecraft EULA，点击 **「导入并创建」**，在后台任务页查看下载与解压进度。

### CurseForge API Key 说明 {#cf-key}

CurseForge 官方接口下载文件要求提供 API Key：

- 常导入 CurseForge 整合包时，可在 **「设置 → 下载与网络 → CurseForge API Key（选填）」** 申请并保存自己的 Key（使用 Windows DPAPI 本地加密保存）。
- **未填 Key 仍可执行导入**：无法解析下载的条目不会令整次导入失败，而是统一列进 **「没装上的文件」**（同时写入服务器文件夹的 `未解析模组清单.txt`）。
- Modrinth `.mrpack` 不需要 API Key。

## 导入现成服务端压缩包的边界 {#serverpack}

导入作者打包的现成服务端压缩包（`.zip`）时遵循以下规则：

- **不重下核心**：直接解压为新服务器，只改写 `server-port` 并按版本补充 `log4shell` 防护参数，正版验证与允许飞行沿用包内 `server.properties`。
- **包内前提**：压缩包中须已包含装好的核心与运行库（Fabric / Paper / 原版需含服务端 jar，Forge / NeoForge 需含已安装完的 `libraries` 文件夹）。
- 若拿到的 Server Pack 内仅含安装器或首次运行脚本（如 `start.bat` / `run.sh`），MineDeck 无法直接识别，请先解压并运行脚本完成加载器安装，再通过 [接管已有服务器](./adopt-and-handover.md) 登记。
- **自动筛选带入安全 JVM 参数**：包内原启动脚本或 `user_jvm_args.txt` 中的 JVM 参数会自动筛选并保留安全的性能调优参数（如垃圾回收、线程栈设置）及模组与服务端自身的 `-D` 属性；内存仍按导入表单填写的值生效，可加载外部程序、执行命令、向外部路径写入或修改代理的参数不会带入，导入结果会明确列出保留与剔除清单。

## 逐个处理「没装上的文件」 {#pending}

当整合包内部分文件因未填 CurseForge Key、下载域不在白名单、缺少校验值、非 `https` 或校验失败未能装入时，会持久保存于服务器文件夹的 `.minedeck/import-pending.json`（及人读版 `导入待决清单.txt`），重启程序不丢失。

只要存在未装上的条目，服务器页头会常驻提示，可在 **任务页**、**页头提示** 或详情页 **「模组 / 插件 → 整合包里没装上的」** 中处理：

1. **跳过**：暂不安装；跳过后仍可在该区域改为使用本地文件补装（`Vanilla 原版` 无插件/模组页，跳过后界面无法再操作）。
2. **用本地文件补齐**：选择手动下载的单个文件或本地文件夹按文件名原样拷入（任务告警中会标明未校验）。
3. **信任站点后下载**：对带校验值的 `https` 公网链接，阅读风险说明并确认后下载；该主机域名会记入 `config.json` 的 `trustedHosts`（界面暂不提供取消信任入口，需停止程序后手动编辑 `config.json` 移除）。

> [!SHOT]
> 要拍什么：服务器详情页「模组 / 插件 → 整合包里没装上的」处理面板（展示「用本地文件」「信任并下载」「跳过」操作行与批次提示）
> 建议尺寸：1200×720

其他限制与边界：

- **落点保护**：「没装上的文件」不可覆盖写入世界存档或 `server.properties`。
- **断点重试与入列**：因网络问题中断时已下载文件有缓存，重试即可；整次初始化全部完成后服务器才加入列表。
- **数据包规则**：CurseForge 清单中放入 `datapacks/` 的数据包不会自动修改现有存档的数据包启用设置。
- **Windows 特殊文件名**：包含 Windows 保留设备名（`CON`、`COM1` 等）、末尾带点/空格或仅大小写不同的重名文件会按规则过滤或保留，并在任务日志写明。
