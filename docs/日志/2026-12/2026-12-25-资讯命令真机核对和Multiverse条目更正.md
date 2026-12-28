# 资讯命令真机核对和 Multiverse-Core 条目更正

接 `2026-12-25-资讯内容审查和更正`。那份日志留下的欠账是：改写后的命令没有在真实的服务器上执行过。

## 要做什么

作者 2026-12-25 的原话：

> 资讯里 12-25 改写过的几条命令在真实服务器上执行一遍：Multiverse-Core 的 `/mv import`（新版 Paper 的命名空间写法和旧写法各一次）、Ledger 的 `/ledger rollback <条件>`、Chunky 在控制台的几条命令。AuthMeReloaded 的登录窗口要真实客户端才看得到，只核对服务端的默认配置和日志，照实写没看到的部分。结果和条目对不上的，改条目并走 PR

## 做了什么

### 真机核对

在 Google 云的 Linux 测试机（Ubuntu x86_64，2 核 8 GB）上依次起真实的服务器，命令都从服务器控制台发出：

| 服务器 | 构建 | 装的东西 |
|---|---|---|
| Paper 1.21.11 | 133 | Multiverse-Core 5.9.0、AuthMeReloaded 6.1.0 |
| Paper 26.1.2 | 74 | Multiverse-Core 5.9.0 |
| Paper 26.3 | 278 | Multiverse-Core 5.9.0、Chunky 1.5.123、AuthMeReloaded 6.1.0 |
| Paper 26.4.1 | 90（BETA） | Multiverse-Core 5.9.0 |
| Fabric，Minecraft 26.4.1 | 加载器 0.20.1 | Ledger 1.3.26 及其前置；Carpet 26.4.1 用来放假人 |

判断「载入的是不是那份地图」的办法：事先在地图的固定坐标放一个标记方块，导入以后用 `execute in <世界> if block …` 查。

结果：

- **Ledger**：对得上。不带条件的 `ledger rollback` 报语法错误；条目的例子 `ledger rollback source:Steve after:2h range:20` 在没有记录时回 `No results for that search`，有记录时回滚成功。记录由 Carpet 的假人 Steve 造出：近处的两处改动恢复，约 27 格外的一处保留。从控制台执行时 `range` 以世界出生点为中心。
- **Chunky**：对得上。`chunky center 0 0`、`chunky radius 5000`、`chunky start`、`chunky pause`、`chunky continue` 都被接受；暂停期间没有新的进度，继续后跑完。半径 200 的任务共 729 个区块（27×27），可知半径的单位是方块。
- **AuthMeReloaded**：服务端对得上。6.1.0 的默认配置里 `settings.registration.dialog.preJoin.enable`、`settings.registration.dialog.postJoin.enable` 都是 `true`；配置注释写明 Spigot 要 1.21.6 及以上、Paper 要 1.21.11 及以上。`authme password <玩家> <新密码>` 对未注册的玩家回 `This user isn't registered!`，注册以后回 `Password changed successfully!`。
- **Multiverse-Core**：`/mv create`、旧版 Paper 上的 `/mv import` 对得上；**上一次改写的第三行（Paper 26.1 及以上的摆法和写法）对不上**，见下。

### Multiverse-Core 在 Paper 26.1 及以上的实际行为

26.1.2、26.3、26.4.1 三个版本一致（标了「仅 26.3」的除外）：

| 地图 | 放在哪 | 命令 | 结果 |
|---|---|---|---|
| 带 `level.dat` 的整份存档（1.21.11 的或新版的） | 服务器文件夹里 | `mv import <文件夹名> normal` | 载入的是原地图。Paper 自动把主世界搬到 `<主世界文件夹>/dimensions/minecraft/<名称>/` |
| 只有 `region`、`data` 的单个世界文件夹 | `<主世界文件夹>/dimensions/<命名空间>/<名称>/` | `mv import <命名空间>:<名称> normal` | 载入的是原地图 |
| 新版的整份存档 | `<主世界文件夹>/dimensions/<命名空间>/<名称>/` | `mv import <命名空间>:<名称> normal` | 回显成功，载入的是新生成的世界 |
| 只有 `region`、`data` 的单个世界文件夹 | 服务器文件夹里 | `mv import <文件夹名> normal` | 回显成功，载入的是新生成的世界（仅 26.3） |
| 1.21.11 的整份存档 | `<主世界文件夹>/dimensions/<命名空间>/<名称>/` | `mv import <命名空间>:<名称> normal` | 载入的是原地图（仅 26.3） |

另有一处会丢数据：整份存档被自动搬迁以后，服务器文件夹里的原文件夹不再保留；存档里的下界没有一起搬过去，也没有找到备份（下界仅在 26.3 上试过，新旧两种目录结构各一次）。

**对上一份日志的更正**：`2026-12-25-资讯内容审查和更正` 的表里写旧写法在 Paper 26.1 及以上「照原文导入不了」，与真机结果不符。旧写法对带 `level.dat` 的整份存档仍然有效；当时依据的 Multiverse 官方入门说明只讲了命名空间的写法，没有提 Paper 的自动搬迁。

### 条目的修改

`website/news/items/multiverse-core.md`，`feed.json` 随之重新生成（只有这一条的正文变化）：

- 用法第三行，原来写「Paper 26.1 及以上，地图要放在 `<主世界文件夹>/dimensions/<命名空间>/<名称>/` 下，命令里的文件夹名改写成 `<命名空间>:<名称>`」，改为区分两种地图：带 `level.dat` 的整份存档照旧写法导入，由 Paper 自动搬迁；只有 `region`、`data` 的单个世界文件夹才放进 `dimensions/` 并写命名空间；放错位置不一定报错，可能载入一个新生成的世界。
- 注意里新增一条：Paper 26.1 及以上导入整份存档以后，原来的文件夹不再保留，存档里的下界不会一起移过去，导入前先另存一份。

其余三条（Ledger、Chunky、AuthMeReloaded）不需要修改。

## 谁做的

- 真机核对：主会话派出的 Claude 子代理（代理类型 `opus-xhigh`，实际模型未确认），没有再委派。
- 条目修改和本日志：主会话（Claude Fable 5.2）。
- 审查：Codex，`gpt-6.3-astra`，思考档 max，只读；会话记录中的模型和思考档与请求一致。
  - 第一轮针对主会话的第一版写法，提出两条 blocking，均成立：没有写明自动搬迁只适用于带 `level.dat` 的整份存档；「放进 `dimensions/` 载入的是新生成的世界」有反例（1.21.11 的整份存档放进去能正常载入）。子代理在报告定稿里也改成了区分两种地图的写法。
  - 条目重写后的增量复看：两条均已解决，没有 blocking；一条措辞意见（「不会报错」改为「不一定报错」）已采纳。

## 验证了什么

- 真机核对的各项结果见上，原始记录（控制台命令和服务器日志）留在仓库外。主会话对照原始记录抽查了 Multiverse-Core 的各种情形和下界一段，Codex 逐句给出了条目新写法在原始记录中的依据。
- 测试机上下载的服务端、插件和模组，除 Fabric 启动器外都核对了官方给出的校验值。测试用的服务器只监听本机回环地址，核对结束后全部删除，机器上原有的 MineDeck 没有改动。
- Windows 开发机上：`node website/news/build-feed.mjs --check` 通过，38 条；`node website/news/build-feed.test.mjs` 55 条通过；`go test ./internal/news` 通过。

## 没做完或没验证的

- 没有真实的客户端，以下没有看到：AuthMeReloaded 的注册和登录窗口、关掉窗口以后的 `/register` 与 `/login`、`/mv tp`、`/ledger inspect`。
- 没有装 Spigot，「Spigot 1.21.6 及以上」只对照了配置文件里的注释。
- Ledger 的 `after:2h` 没有用超过 2 小时的旧记录验证时间条件。
- 下界没有被搬迁只在 Paper 26.3 上试过，末地没有试；Paper 26.4.1 用的是 BETA 构建。
- 修改后的条目没有在程序的资讯页里看过排版，只过了清单的格式检查。
- 官网上的清单要重新部署官网才会更新，本次没有部署。

## 留给下一位的

- 程序先取官网的清单，取不到才直连 GitHub。本次合并后 GitHub 上的清单即为更正后的内容，官网那一份要等下一次部署。
- 自动搬迁时不保留原文件夹、不带下界是 Paper 与 Multiverse-Core 的行为，条目只做提醒，MineDeck 没有处理。
