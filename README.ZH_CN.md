<p align="center">
  <img src="./image/app-icon.png" alt="SVC" width="160">
</p>

# SVC（SDK Version Control / SDK 版本管理器）

一个跨平台桌面应用，用于统一管理多种 SDK（Node.js、JDK、Go、Python、Rust 等）的版本安装、切换、环境变量配置，以及带完整性校验的应用内自更新。

[English Documentation](README.md)

## 功能特性

### SDK 管理
- **支持 33 种 SDK**：Node.js、JDK、Go、Python、Rust、Ruby、.NET、PHP、Perl、Bun、Deno、Zig、Kotlin、Maven、Gradle、CMake、just、Buf、sbt、Protocol Buffers、Flutter、Android、Dart、Helm、Kustomize、k9s、OpenTofu、Terraform、kubectl、uv、GitHub CLI、DuckDB、Nushell
- **一键安装**：从官方源获取可用版本列表，一键下载安装
- **版本切换**：已安装版本可快速切换，无需重新下载
- **重新安装**：已安装版本支持覆盖安装
- **导入配置**：支持从本地压缩包、文件夹导入，或一键导入 PATH 中检测到的 SDK

### Shim 机制
- 为多 bin 目录的 SDK 自动生成 shim（如 Rust 的 `cargo/bin` + `rustc/bin`）
- 透明路由命令到当前激活版本，不污染 PATH
- 跨平台 shim 执行器（Unix shell 脚本 + Windows 批处理）

### 包管理器
- 自动检测并安装各 SDK 对应的包管理器（npm、yarn、pnpm、pip、gem、cargo 等）
- 支持包管理器版本更新

### 环境配置
- **自动 PATH 管理**：安装/切换版本后自动配置系统环境变量
- **自定义安装位置**：支持自定义 SDK 存储目录，迁移时自动更新 PATH 并备份到桌面
- **PATH 信息查看**：可视化查看当前 PATH 中的 SDK 相关条目，检测系统级环境变量冲突
- **Shell RC 编辑**：自动编辑 `.bashrc`/`.zshrc`/`.profile`/PowerShell profile 让 shim 生效

### 系统设置
- **窗口**：以适配桌面的尺寸打开（默认 1000x700，夹紧到屏幕的 80%，不小于 900x600），保持可调整大小，桌面变小时自动收回屏幕内。
- **主题切换**：暗色/亮色/跟随系统，Windows 与 macOS 上窗口标题栏同步变色。Linux 的标题栏由窗口管理器按系统主题绘制（服务端装饰），应用内部与对话框跟随应用主题
- **多语言**：中文 / English
- **代理配置**：支持系统代理或自定义代理，可测试连通性（百度 / Google）
- **GitHub 镜像**：通过可配置镜像加速 GitHub 下载（如 `https://ghfast.top`）
- **下载线程**：多线程分段下载，服务器不支持 range 时自动回退单线程
- **Endpoint 自定义**：各 SDK 下载源可配置自定义端点
- **缓存清理**：一键清理临时下载缓存和未激活的 SDK 版本
- **日志管理**：应用内查看、搜索、清理日志

### 应用内自更新（v1.0.0 起）
- **GitHub Releases**：检测、下载、应用更新全程在应用内完成，无需手动重装
- **SHA256 校验**：下载的二进制在替换前会与发布的校验和比对；损坏或被篡改的产物会被拒绝并删除
- **一次性回滚**：每次升级会备份上一版本到 `<exe>.bak`；应用内「回滚」按钮可恢复到紧邻的上一版本
- **跨平台替换**：Unix 用 shell 脚本（`pgrep` 等待 → 备份 → 替换 → 重启）；Windows 用批处理脚本（`tasklist` 等待 → 备份 → 替换 → 重启）处理运行中二进制锁
- **产物命名**：`svc-{version}-{os}-{arch}.{ext}`（amd64 → x64），每个 release 附带独立的 `sha256sums.txt`

### 命令行界面（v3.0.0 起）
- **一个二进制、两个外壳**：桌面入口打开窗口，`svc <命令>` 执行命令（裸 `svc` 打印帮助）——两者调用同一套服务、读写同一批文件
- **功能全覆盖**：窗口里的每个操作都有对应命令，从 `svc install` 到 `svc self update`
- **可脚本化**：`--json` 让 stdout 只输出一个机器可读文档、进度转到 stderr，`| jq` 和 `$( )` 都能直接用
- **不出意外**：任何命令都不会弹窗、不会打开文件选择框，也不会重新拉起应用
- **稳定的退出码**：0–7，与 GUI 翻译的是同一套错误码

完整参考见[命令行](#命令行)。

### 用户体验
- **下载进度**：实时显示下载速度、进度和剩余大小
- **复制下载链接**：支持复制 SDK 下载 URL
- **二次确认**：敏感操作（切换版本、重装、迁移目录、回滚等）均需确认弹窗
- **状态指示**：侧栏彩色圆点标识各 SDK 配置状态（绿色=已配置，黄色=仅PATH，红色=未配置）

### 使用案例
#### 主页
![主页](./image/home_cn.png)
#### Node.js
![Node.js](./image/nodejs_cn.png)
#### Jdk
![Jdk](./image/jdk_cn.png)
#### 一键导入安装
![download](./image/download_cn.png)
#### 非SVC管理提示
![SVC](./image/sys_path_check_cn.png)
#### 设置
![setting](./image/setting_cn.png)

## 命令行

`svc` 是一个二进制、两个外壳。图形界面从桌面入口启动（开始菜单、Applications 或应用启动器）；在终端里，不带参数的 `svc` 打印帮助，`svc <命令>` 像普通 CLI 一样执行完就退出。两个外壳调用同一套服务、读写同一批文件，所以在终端装的版本会出现在窗口里，窗口里激活的版本也正是 `svc current` 报出来的那一个。窗口监听共享的磁盘状态，CLI 命令改动后自动重拉（侧栏刷新按钮、回到窗口焦点也会触发刷新），终端装完不用重启窗口。命令树自 v3.0.0 起提供：更早的版本只认 `init`、`setup`、`version` 与 `help`，其它参数一律打开窗口。

```bash
svc list                          # 每个 SDK 及其本地状态
svc versions nodejs --lts         # 可安装的版本，从新到旧
svc install nodejs 22.11.0        # 下载、校验、激活
svc switch nodejs 20.18.0         # 把 shim 指向已安装的版本
svc current nodejs                # 只输出激活版本
svc doctor                        # 自检 SVC 自身的安装，能修的就修
svc self update                   # 更新 SVC 自己
```

所有命令都满足两条保证：

- **不弹窗、不打开文件选择框。** 需要路径的命令用参数给（`svc import nodejs ./node-v22.11.0.tar.xz`），需要确认的命令用 `--yes`。
- **不重新拉起。** `svc self update` 与 `svc self rollback` 把二进制交给替换脚本后以 0 退出；下次运行 `svc` 时新版本已经就位。

`svc <命令> --help` 会打印该命令的完整说明、参数与退出码。

`svc man` 会把同样的内容写成 roff 手册页，因此 `man svc`、`man svc-install` 也能用。不带参数时写入 `~/.local/share/man/man1`（或 `$XDG_DATA_HOME/man/man1`）——因为 `~/.local/bin` 在 PATH 上，man-db 会搜索该目录，macOS 27 的 man 默认也搜索（27.3 实测）；更老的 macOS 需要把它的上级目录加进 `MANPATH`，或按路径阅读。

shim 跟随 SDK bin 目录的实际内容，而不只是安装时的快照：之后装的工具（`pip install ruff`、`npm install -g yarn`、`gem install ……`）会在下一次写级启动、`svc doctor`、同版本 `svc switch`、以及 `svc pkg install/update/uninstall` 刚结束时获得 shim。stale 条目（工具被卸载、版本目录被重置）以同样方式清理。另外，激活 SDK 的用户全局工具目录——`GOPATH/bin`、`CARGO_HOME/bin`、`~/.dotnet/tools`、`~/.pub-cache/bin`、`COMPOSER_HOME/vendor/bin`——是 `~/.svc.rc`（Windows 上为注册表 PATH）里的普通 PATH 条目，绝不是 shim：它们天生跨版本。Android 的 `platform-tools` 与 `emulator` 也在 shim 扫描范围内，`sdkmanager` 后装同样可达。未登记 shim 命令的 argv0 会以退出码 1 拒绝并提示 `svc doctor`——绝不落回 svc CLI，因此 `ruff --version` 这类探活不可能拿 svc 的版本假成功。

在 Windows 上，终端里的 `svc` 命中的是 `~/.svc/shims` 里的控制台子系统 shim（应用首次启动或 `svc init` 时把该目录加入 PATH）。app 二进制本身是 GUI 子系统：cmd.exe 不会等待它，交互式输出也看不见，所以 shim 把整个调用转发给 app 二进制、中继标准输入输出、并以 app 的退出码退出。管道、`svc ... && ...`、`%ERRORLEVEL%` 的表现与原生 CLI 工具完全一致。app 会把自己的路径记录到 `settings.json`（`appPath`），安装目录搬走后 shim 依然找得到。

### 兼容的旧命令

下面这些早于 CLI 存在，行为一直保持原样。其中 `svc version` 尤其如此：有脚本在解析它，所以那一行输出是冻结的。变过的只有 `svc help`——现在由命令树接管，打印的是真实命令树，而不是过去那份写死的四行列表。

| 调用方式 | 行为 |
|---|---|
| `svc` | 打印帮助，退出码 0（图形界面从桌面入口启动） |
| `svc init`、`svc setup` | 一次性 shim 初始化：创建 `~/.svc/shims` 并写入 `.svc.rc` 的 source 行 |
| `svc version`、`svc -v`、`svc --version` | 打印单行版本号 |
| `svc help`、`svc -h`、`svc --help` | 打印命令树 |

### 全局参数

| 参数 | 作用 |
|---|---|
| `-h`、`--help` | 打印你所询问的那个命令的帮助 |
| `--json` | stdout 输出机器可读 JSON；进度与提示转到 stderr |
| `-q`、`--quiet` | 只输出结果与错误——没有进度，没有提示 |
| `-y`、`--yes` | 对所有确认提示回答「是」 |
| `--no-color` | 绝不输出 ANSI 颜色序列 |
| `--no-wait` | 有其他 SVC 操作持锁时直接以退出码 7 失败，而不是等待 |
| `--lang zh\|en` | 消息语言——结果、错误、帮助与用法。默认取 `$SVC_LANG`，其次取 `settings.json` 里的 `language` |
| `--install-path <dir>` | 仅本次运行使用另一个 SVC home；不会写盘 |

### 输出

输出模式由环境决定，而不是由参数决定：

| 场景 | 输出 |
|---|---|
| 交互式终端 | 彩色进度条、表格、确认提示 |
| 管道或 CI（stdout 不是 tty） | 每个阶段一行纯文本，按整十百分比打点；无颜色；本该询问的命令直接报错并要求加 `--yes` |
| `--json` | 结果以 JSON 走 stdout；进度以每行一个 JSON 对象走 stderr |

**stdout 只放结果。** 进度、警告、等锁提示、补充说明全部走 stderr——正因如此 `svc list | grep`、`NODE_DIR=$(svc dir nodejs)/$(svc current nodejs)` 和 `svc install --json ... | jq` 才是安全的。

### 退出码

退出码是契约，保持稳定：脚本应当依赖数字，而不是去解析一句会被本地化的文案。

| 码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 未分类失败 |
| 2 | 用法错误——参数缺失、未知命令或参数、SDK 布局不允许的操作 |
| 3 | 找不到——未知 SDK、路径不存在、版本目录缺失、无备份可回滚、该平台的 release 产物不存在 |
| 4 | 完整性——校验和不匹配、SDK 目录不完整、版本不匹配 |
| 5 | 已取消——SIGINT，或确认提示被拒绝 |
| 6 | 网络——HTTP 状态码、代理策略、不允许的协议 |
| 7 | 忙——有其他 SVC 进程持有操作锁，且传了 `--no-wait` |

### 命令

括号内是别名。

**查看**

| 命令 | 输出内容 |
|---|---|
| `svc list`（`ls`） | 每个 SDK：激活版本、已装版本数、PATH 状态、冲突 |
| `svc status <sdk>` | 单个 SDK 的全部信息：激活版本、所有已装版本、安装目录、PATH 上那份自报的版本、系统冲突 |
| `svc current [<sdk>]` | 只输出激活版本，因此 `$(svc current nodejs)` 可直接内联使用。不带参数则列出所有 SDK。没有激活版本时输出为空且仍退出 0 |
| `svc dir <sdk>` | 安装目录 |
| `svc url <sdk> <version>` | 下载 URL，已套用配置好的代理与 GitHub 镜像 |
| `svc conflicts <sdk>` | 与 shim 竞争的系统 PATH 与环境变量条目。无论是否发现冲突都退出 0 |
| `svc path` | 所有看起来像 SDK 的 PATH 条目、SVC 把它识别成了什么、以及是否已由 SVC 接管 |
| `svc storage` | 每个 SDK 的磁盘占用、版本数、激活版本，以及残留的下载缓存 |
| `svc about` | SVC 自身的版本、构建所用的 Go 版本、协议与仓库地址 |

**安装与切换**

| 命令 | 作用 |
|---|---|
| `svc versions <sdk>` | 可安装的版本，标注最新、已装、当前激活与 LTS。支持 `--lts`、`--limit N`、`--offline`、`--refresh` |
| `svc install <sdk> <version>` | 下载、校验并激活。激活不是可选项——安装同时会把 shim 指向新版本 |
| `svc switch <sdk> <version>` | 把 shim 与环境变量指向已安装的版本——全局默认版本，对所有目录生效。之后需要重开终端。切到已激活的版本不再空操作，而是把 shim 与 bin 目录对齐 |
| `svc reinstall <sdk> <version>` | 重新下载已安装的版本并覆盖其目录。该版本必须已经安装 |
| `svc uninstall <sdk> <version>`（`rm`） | 删除某个版本的目录。允许卸载当前激活版本，会给出警告并退出 0 |
| `svc import <sdk> [<path>]` | 把压缩包或目录拷进 SVC 存储，检测其版本并激活 |
| `svc import <sdk> --from-path` | 导入该 SDK 命令当前在系统 PATH 上解析到的那一份 |
| `svc doctor` | 跑完所有自检，修好一次启动能修的，其余如实报告。会把 shim 与激活版本的 bin 目录对齐（补后装工具、清 stale 条目）并报告修了什么。有异常时退出 1 |

**项目**

仓库可以在根目录放一份 `.svc.toml` 来固定 SDK 版本——每行一个 `nodejs = "20.11.0"`。从当前目录逐级向上找到最近的一份，遇到所属 git 根就停；用户主目录永远不算项目。在该目录里，shim 解析固定的版本并注入那个版本的环境变量，所以 `node -v` 打印的就是文件里写的版本。固定了一个没装的版本是硬错误——绝不回退到全局版本。

| 命令 | 作用 |
|---|---|
| `svc use <sdk> <version>` | 把已安装的版本固定到当前项目的 `.svc.toml`（没有就建在当前目录）。`--project <dir>` 指定另一个项目，`--global` 等于 `svc switch`，`--unset` 删除固定 |
| `svc project list`（`ls`） | 每个已登记的项目及它固定的版本 |
| `svc project add <dir>` | 把目录登记进窗口的项目页。只登记——不会在目录里创建任何文件 |
| `svc project remove <dir>`（`rm`） | 取消登记。仓库里的 `.svc.toml` 原样保留 |
| `svc project prune` | 取消登记所有目录已不存在的项目。目录还在的项目会保留，即使它的 `.svc.toml` 写坏了、等你修 |

`svc list`、`svc status`、`svc current`、`svc dir`、`svc versions` 默认仍回答全局配置；给它们任意一个加 `--project` 就切换到项目视图（项目固定、全局版本、生效版本、来源）。在终端里，如果有 `.svc.toml` 管着当前目录，这些命令会在 stderr 提示一行，免得全局答案看起来和 shim 实际运行的版本矛盾。

**包管理器与 npm**

| 命令 | 作用 |
|---|---|
| `svc pkg list <sdk>` | 某个 SDK 的包管理器及其版本 |
| `svc pkg install <name>` | 安装一个包管理器；其命令立即获得 shim |
| `svc pkg update <name>` | 把某个包管理器更新到最新版本 |
| `svc pkg registry` | 当前激活 Node.js 的 npm 源 |
| `svc pkg registry set <url\|official\|china>` | 切换 npm 源 |
| `svc pkg global list` | 全局安装的 npm 包 |
| `svc pkg global install <package>` | 在当前激活的 Node.js 里全局安装一个包 |
| `svc pkg global update <package>` | 把某个全局包更新到最新版本 |
| `svc pkg global uninstall <package>` | 移除一个全局安装的 npm 包 |

这个命令组叫 `pkg` 而不是 `npm`：子命令名不得与任何 SDK 装出来的二进制同名，而每个 Node.js 都自带 `npm`。

**清理与日志**

| 命令 | 作用 |
|---|---|
| `svc clean tmp` | 清空下载与解压缓存 |
| `svc clean logs` | 删除所有 SVC 日志文件，并重新打开一个空的当日日志 |
| `svc clean inactive <sdk>` | 删除某个 SDK 除激活版本外的所有版本 |
| `svc logs list` | 列出 SVC 自己的日志文件 |
| `svc logs show <file>` | 打印其中一个 |
| `svc logs dir` | 日志目录 |
| `svc logs rm <file>...` | 删除日志文件 |

单独运行 `svc clean` 只会列出可选目标，什么都不删。

**设置与下载端点**

| 命令 | 作用 |
|---|---|
| `svc settings show` | 生效中的设置，GitHub token 以掩码显示 |
| `svc settings set <key> <value>` | 修改一项设置：`theme`、`language`、`downloadThreads`、`githubMirror`、`proxy.enabled`、`proxy.mode`、`proxy.url`、`proxy.protocol`、`installPath` |
| `svc settings token` | 保存 GitHub token，从 stdin 读取，因此不会进入 shell 历史。`--clear` 用于清除 |
| `svc settings check-proxy [url...]` | 测试配置好的代理能否访问某个站点 |
| `svc endpoints list` | 每个 SDK 的默认与生效下载端点 |
| `svc endpoints set <sdk> <url>` | 覆盖某个 SDK 的下载端点 |
| `svc endpoints unset <sdk>` | 恢复该 SDK 的默认端点 |

`svc settings` 也可写作 `svc config`。`settings set installPath` 不是改一个字段：它会迁移整棵 SDK 目录树、把旧目录备份到桌面，并在新位置重跑 shim 初始化。

**SVC 自身**

| 命令 | 作用 |
|---|---|
| `svc self check` | 是否已发布更新的 SVC 版本 |
| `svc self update` | 下载新版本、校验其校验和，并把运行中的二进制交给替换脚本 |
| `svc self rollback` | 恢复上次升级留下的 `<exe>.bak` |
| `svc man [<directory>]` | 为所有命令生成 roff man 手册页，使用本次运行的语言。默认写入 `$XDG_DATA_HOME/man/man1` 或 `~/.local/share/man/man1`；Windows 没有 man(1)，需显式指定目录 |
| `svc mcp` | 跑 MCP 服务器：AI 助手把它作为子进程拉起，通过 stdin/stdout 调用只读工具（`svc_list`、`svc_status`、`svc_current`、`svc_versions`、`svc_doctor`、`svc_about`） |

### 并发

所有会改动 SVC 所管内容的命令——`install`、`reinstall`、`switch`、`use`、`project add`、`project remove`、`project prune`、`uninstall`、`import`、`clean tmp`、`clean inactive`、`pkg` 下的各类变更、`settings set`、`settings token`、`endpoints set`、`endpoints unset`、`self update`、`self rollback`——在动 `config.json`、`shims.json` 或 shell rc 之前，都会对 SVC 目录取一把跨进程锁。因此终端与开着的窗口之间是排队执行，而不是互相竞争。默认行为是等待，并在 stderr 上说明；加 `--no-wait` 则直接以退出码 7 失败。

日志类命令是例外，不取锁：它们只动日志目录，每个 SVC 进程都独立往里写，而在一个正在运行的进程脚下被删掉的日志文件会被重新创建。

### Shell 补全

```bash
svc completion bash        # 装进你的 bash 补全目录
svc completion zsh         # 作为 _svc 装进 $fpath 上的某个目录
svc completion fish        # 装进 ~/.config/fish/completions
svc completion powershell  # 装进你的 PowerShell profile
```

候选项来自命令树、已注册的 SDK 标识符和已安装的版本。补全参数时绝不联网，所以按 Tab 不会把 shell 卡住。

### Agent 技能

`skills/svc` 是一份 [Codex 技能](https://github.com/openai/skills)：AI agent 在调用这套 CLI 之前先读的说明。它写的是单看 `--help` 容易搞错的那几条——绝不裸跑 `svc`、任何写操作都带 `--yes`、解析用 `--json` 而不是表格、每个退出码的含义——完整的命令表在 `skills/svc/references/commands.md`。`skill_test.go` 会拿真实命令树去比对这两个文件，所以这份技能不会像手抄的清单那样悄悄过期。

```bash
cp -R skills/svc ~/.codex/skills/svc     # 或者让 Codex 的 skill-installer 去仓库里拉
```

它只是文档：没有任何二进制会读它，`svc <command> --help` 始终是权威。

## 与同类工具的对比优势

| 对比项 | SVC（本项目） | nvm / sdkman / pyenv 等 | VS Code 插件 |
|---|:---:|:---:|:---:|
| SDK 统一管理（33 种） | ✅ | ❌ 单一 SDK | ❌ 分散 |
| 图形化界面 | ✅ | ❌ 命令行 | ✅ |
| 覆盖相同操作的命令行 | ✅ | ✅ | ❌ |
| 自动配置 PATH | ✅ | ⚠️ 需配置 shell | ❌ |
| 跨平台桌面应用 | ✅ | ✅ | ✅ |
| 多线程下载 | ✅ | ❌ | – |
| 自定义下载源 | ✅ | ⚠️ 部分支持 | – |
| GitHub 镜像加速 | ✅ | ❌ | – |
| 包管理器配套 | ✅ | ⚠️ 部分支持 | – |
| PATH 可视化 | ✅ | ❌ | ❌ |
| 一键导入 SDK（压缩包/文件夹/PATH） | ✅ | ❌ | ❌ |
| 多 bin 目录 SDK 的 Shim 机制 | ✅ | ❌ | ❌ |
| 安装位置迁移+自动备份 | ✅ | ❌ | ❌ |
| 系统级生效（所有 IDE/终端可用） | ✅ | ⚠️ 仅当前 shell | ❌ 仅 VS Code |
| 冲突检测与清理 | ✅ | ❌ | ❌ |
| 应用内自更新 + SHA256 + 回滚 | ✅ | ⚠️ 部分（无回滚） | ❌ |

### 总结

这个项目的核心优势在于 **「一站式、图形化、跨平台」** 的 SDK 版本管理体验。它解决了开发者需要安装和管理多种 SDK 版本的痛点，将原本需要通过多个命令行工具（nvm、sdkman、pyenv、rustup 等）完成的工作，统一到一个直观的桌面应用中。

不用再为每种语言记一套 CLI 命令，不用再折腾 shell 配置文件，不用再忍受 PATH 越来越长 —— 一套图形界面加一套命令，在 Windows、macOS、Linux 上体验完全一致。按场景挑外壳即可：探索用窗口，脚本与 CI 用[命令行](#命令行)。

## 技术栈

- **后端**：Go 1.25 + Wails v2
- **前端**：React + TypeScript + Vite + Ant Design
- **桌面框架**：Wails v2（WebView2 / WebKitGTK）

## 项目结构

```
svc/
├── main.go                    # 入口（shim 模式 / CLI / GUI 分发）
├── i18n_embed.go              # go:embed 胶水：CLI 与 GUI 共用的 i18n catalog
├── about.json                 # 应用信息（版本、协议、updateUrl）
├── internal/
│   ├── cli/                   # 命令行外壳：cobra 命令树、输出层、退出码
│   │   ├── clirt/             # 运行时适配器（信号、退出），以接口解耦
│   │   └── i18n/              # 与 GUI 共用文案的 catalog 读取层
│   ├── gui/                   # Wails 绑定门面：App 结构体、主题、窗口、状态监听
│   ├── appcore/               # GUI 与 CLI 共用的服务层引导
│   ├── apperr/                # 带类型的错误码，两个外壳各自翻译
│   ├── svclock/               # 跨进程操作锁（flock / LockFileEx）
│   ├── detach/                # 无窗口后台 spawn
│   ├── installer/             # SDK 安装/切换/取消 + 版本状态
│   ├── importer/              # 从压缩包/文件夹/PATH 导入 SDK
│   ├── storage/               # 卸载、存储统计、缓存、安装位置迁移
│   ├── update/                # 自更新：检查/下载/应用/回滚
│   ├── pkgmgr/                # 包管理器检测与安装
│   ├── proxy/                 # 代理配置、GitHub 镜像、SSRF 防护检查
│   ├── settings/              # 设置策略（token 掩码、保存保护）
│   ├── logmgr/                # 日志文件管理
│   ├── helpers/               # 纯工具：命令构建、env、版本、路径
│   ├── wailsrt/               # Wails 运行时接口（解耦服务层）
│   ├── packaging/             # 构建产物内容测试（NSIS 模板）
│   ├── config/                # 配置（settings、install path、shell 检测）
│   ├── downloader/            # 多线程 HTTP 下载器（支持代理）
│   ├── extractor/             # 压缩包解压（zip、tar.gz、7z 等）
│   ├── logger/                # 结构化日志
│   ├── pathmgr/               # PATH 环境变量管理（unix/windows）
│   ├── fsutil/                # 各服务共用的文件系统工具
│   ├── migrate/               # 磁盘布局迁移
│   ├── shim/                  # Shim 执行器 + 参数检测
│   ├── shimmanager/           # Shim 安装 + shell RC 编辑
│   └── sdk/                   # 各 SDK 的版本获取、安装逻辑
├── frontend/
│   ├── src/
│   │   ├── App.tsx            # 主组件
│   │   ├── components/        # Sidebar、DetailPanel、Settings 等
│   │   ├── i18n/              # en / zh 翻译文件
│   │   └── types/             # TypeScript 类型定义
│   └── wailsjs/               # Wails 自动生成的绑定
├── skills/
│   └── svc/                   # Agent 技能：AI agent 该如何调用这套 CLI
├── winres/                    # Windows 资源（图标、清单）
└── .github/workflows/
    ├── ci.yml                 # PR 上的 lint + test + commit-lint
    └── build.yml              # tag 推送时 6 平台构建 + 发布
```

## 数据存储

- **SDK 安装目录**：默认 `~/.svc/`（可自定义），结构为 `~/.svc/{sdk-type}/{version}/`
- **Shim 目录**：`~/.svc/shims/`（加入 PATH；路由到激活版本）
- **应用配置**：`~/.svc/settings.json`（主题、语言、代理、端点等）
- **日志**：`~/.svc/logs/`
- **更新备份**：运行中二进制旁的 `<exe>.bak`（每次升级生成）

## 开发

### 环境要求
- Go 1.25+
- Node.js 18+
- Wails CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- 仅 Linux 需要：`libgtk-3-dev libwebkit2gtk-4.0-dev libayatana-appindicator3-dev librsvg2-dev`

### 启动开发服务器

```bash
wails dev
```

### 构建

```bash
# 当前平台
wails build

# 指定输出文件名
wails build -o svc
```

### 跨平台打包说明

Wails v2 不支持交叉编译 Linux（CGO 链接 webkit2gtk/gtk），Linux ARM64 需用 native runner。Windows ARM64 和 macOS ARM64 可在 amd64 runner 上交叉编译（无 CGO）。

## 安装

从 [Releases](https://github.com/mose-x/svc/releases/latest) 下载对应平台的产物：

| 平台 | 产物名 |
|---|---|
| Windows x64 | `svc-{ver}-windows-x64.exe` |
| Windows arm64 | `svc-{ver}-windows-arm64.exe` |
| macOS x64 | `svc-{ver}-macos-x64.dmg` |
| macOS arm64 (Apple Silicon) | `svc-{ver}-macos-arm64.dmg` |
| Linux x64 — Ubuntu 22.04（WebKit 4.0） | `svc-{ver}-linux-x64-22.deb` |
| Linux x64 — Ubuntu 24.04（WebKit 4.1） | `svc-{ver}-linux-x64-24.deb` |
| Linux arm64 — Ubuntu 22.04（WebKit 4.0） | `svc-{ver}-linux-arm64-22.deb` |
| Linux arm64 — Ubuntu 24.04（WebKit 4.1） | `svc-{ver}-linux-arm64-24.deb` |
| Linux x64 / arm64 — Fedora ≤41 / RHEL（WebKit 4.0） | `svc-{ver}-linux-x64-40.rpm`、`svc-{ver}-linux-arm64-40.rpm` |
| Linux x64 / arm64 — Fedora 42+（WebKit 4.1） | `svc-{ver}-linux-x64-41.rpm`、`svc-{ver}-linux-arm64-41.rpm` |

用发布的校验文件验证完整性：

```bash
sha256sum -c sha256sums.txt --ignore-missing
```

### Apple Silicon

两个 macOS 产物的打包方式不同，因为两种架构没有共同的最优解。Intel 故意不签名：未签名且带隔离属性的 `.app` 还留着「右键 → 打开」这条旁路，而 ad-hoc 签名的会被判成「已损坏」且完全没有旁路。arm64 不能不签名 —— 内核拒绝 exec 没有代码签名的 arm64 Mach-O，launchd 报 `Launchd job spawn failed`、POSIX 错误 163 —— 所以它带 ad-hoc 签名出厂，而 ad-hoc **加**隔离属性正好就是那条绕不过去的「已损坏」。

隔离属性是**下载它的那个程序**打上去的，不是 `.dmg` 自带的，所以下载方式就是全部的决定：

```bash
# curl 不会打隔离属性，从这个 DMG 拖出来的应用第一次双击就能打开。
curl -L -o ~/Downloads/svc.dmg \
  https://github.com/mose-x/svc/releases/latest/download/svc-{ver}-macos-arm64.dmg
open ~/Downloads/svc.dmg
```

`{ver}` 是[发布页](https://github.com/mose-x/svc/releases/latest)上写的那个版本号。浏览器下载会打上这个属性，Gatekeeper 随后把应用判成「已损坏」且没有任何可点的按钮，所以装完之后清一次：

```bash
xattr -dr com.apple.quarantine /Applications/svc.app
```

Homebrew 的 cask 下载同样会打上这个属性，所以 Apple Silicon 上的 cask 安装也以同一条命令收尾。

`scripts/run-first-installed-local-mac.sh` 会按自己运行的架构选对组合。严格 MDM 纳管的 Mac 会直接拒绝 ad-hoc 签名并在 exec 时杀掉进程，两种组合都不成立：那种机器只能用 Developer ID 签名 + 公证的构建，或让管理者在 MDM 里加白名单。有 sudo 权限的纳管机器改用 `scripts/run-first-installed-local-mac-mdm.sh`；完整决策矩阵、给 IT 的白名单信息和本地打包流程见 [docs/mdm-install.md](docs/mdm-install.md)。

### Homebrew（macOS）

```bash
brew trust mose-x/tap
brew tap mose-x/tap
brew install --cask mose-x/tap/svc
```

安装的是最新 release 的 `.dmg`，会放进 `/Applications`，同时通过 Homebrew 自己的前缀（Intel 是 `/usr/local/bin/svc`，Apple Silicon 是 `/opt/homebrew/bin/svc`）把命令行挂到 PATH 上，指向 `/Applications/svc.app/Contents/MacOS/svc`，和窗口启动的是同一个二进制。与 Homebrew 无关，应用每次启动还会自愈一个用户级 CLI 链接 `~/.local/bin/svc`，并通过 `~/.svc.rc` 把 `~/.local/bin` 加进 PATH——全程不需要 root；这是所有安装方式的标准 CLI 位置。因此在 macOS 上[命令行](#命令行)一节不需要任何额外配置，`brew uninstall` 也会把这个链接一并撤掉。cask 位于 [mose-x/homebrew-tap](https://github.com/mose-x/homebrew-tap)。Homebrew 只是可选路径：直接用[安装](#安装)一节的下载链接即可，不需要下面这些。

Intel 上应用没有签名，下载来的文件还带着隔离属性，所以 Gatekeeper 会在它输出任何内容之前就把这个二进制杀掉：`svc list` 以 `137` 退出且毫无提示。在访达里放行一次（`/Applications` 中右键 `svc` → 打开 → 在弹窗里再点打开），此后窗口和终端命令都能正常用。Apple Silicon 上根本不会出现这个放行入口 —— arm64 产物必须带签名，而「已签名 + 带隔离」会被判成「已损坏」，所以要改成清隔离属性，见 [Apple Silicon](#apple-silicon)。这个先后顺序写在 `brew info --cask mose-x/tap/svc` 的注意事项里，其余几条也一样：卸载后会保留 `~/.svc` 以及 shell 配置里的 `source ~/.svc.rc` 这一行。

Homebrew 7 会拒绝加载未信任第三方 tap 的**任何**条目，上面的全限定名也不例外，所以 `brew trust mose-x/tap` 要放在最前面。它是幂等的，而且不要求 tap 已经存在，因此这个顺序在从没见过该 tap 的机器上同样成立。Homebrew 6 只对短名（`brew install --cask svc`）要求信任；两者都可以用 `brew untrust mose-x/tap` 撤销。

信任状态按用户记录在 `~/.homebrew/trust.json`（设置了 `$XDG_CONFIG_HOME` 时是 `$XDG_CONFIG_HOME/homebrew/trust.json`），不在 tap 目录里，所以 `brew untap`/`brew tap` 和 `brew update` 都不会清掉它 —— 但重装 Homebrew、换机器或换 macOS 账号都要再执行一次。`brew trust` 命令本身需要 Homebrew 5.1.15 及以上；更老的版本既不强制信任也没有这个命令。执行之前 `brew tap-info mose-x/tap` 会显示 `Untrusted`，这是预期且无害的。请用它而不是 `HOMEBREW_NO_REQUIRE_TAP_TRUST` —— 后者已被上游标记为废弃并将移除。

## 自动更新机制

不需要任何清单文件。应用请求 [about.json](about.json) 里 `updateUrl` 指向的 GitHub Releases API（`https://api.github.com/repos/mose-x/svc/releases/latest`），去掉结尾的 `/latest` 以便按创建时间倒序读取 release **列表**，再从 `tag_name` 取版本、从 `body` 取更新日志、从 `assets[]` 取下载地址。带预发布后缀的 tag（`-rc1`、`-beta`、`-alpha`、`-pre`、`-dev`）会被跳过，因此只会推送纯 `vX.Y.Z`，与 GitHub 自己是否标为 pre-release 无关。每个 release 还会附带独立的 `sha256sums.txt`。

### 更新流程

1. **检查**：应用内「检查更新」读取 release 列表，选出最新的稳定 tag，与当前运行版本按语义化版本比较。
2. **下载**：用户点「下载并安装」；新二进制下载到临时路径，实时显示进度，应用配置的 GitHub 镜像和代理。
3. **校验**：按文件名在该 release 的 `sha256sums.txt` 资源里查出期望摘要，与实际下载到的文件算出的 SHA256 比对。不匹配则删除临时文件并中止更新（防御 CDN 篡改或下载不完整）。如果某个 release 没有 `sha256sums.txt`，则记录一条警告并跳过校验，这样老版本依然可以更新。
4. **应用**：生成 shell/batch 脚本，等待应用退出 → 备份当前二进制到 `<exe>.bak` → 替换为新版本 → 重启。在 macOS 上还会重写 bundle 内 `Info.plist` 的 `CFBundleShortVersionString`、`CFBundleVersion`、`CFBundleName` 和 `CFBundleDisplayName` —— 只换二进制的话这几个值会留在旧版本上。arm64 上随后还会把内层二进制和 bundle 重签成 ad-hoc —— 换二进制和改 plist 各自都会破坏 seal，而 seal 损坏的 arm64 bundle 起不来。该脚本由**正在运行的**二进制渲染，所以显示名的变更要等到「已经知道新名字的版本」去执行更新时才会落到 bundle 上；重签也只能是 ad-hoc —— 用户机器上没有 Developer ID 私钥。
5. **回滚**（可选）：新版本出问题时，设置页的「回滚」通过同样的等待-替换-重启模式恢复 `<exe>.bak`。一次性 —— `.bak` 始终指向紧邻的上一版本。

### 资源选择

`matchPlatformAsset` 按文件名从 `assets[]` 里挑出当前平台的资源，遵循 `svc-<ver>-<os>-<arch><ext>` 的构建约定。Go 的两个取值都不能直接匹配文件名：`runtime.GOOS` 的 `darwin` 对应 `macos`，`runtime.GOARCH` 的 `amd64` 对应 `x64`。

| 平台 | 自更新用的资源 | 有意跳过的 |
| --- | --- | --- |
| Windows x64 / arm64 | `svc-<ver>-windows-x64.exe`、`svc-<ver>-windows-arm64.exe` | `*-installer.exe` —— 仅用于首次安装，且运行它需要 UAC |
| macOS x64 / arm64 | `svc-<ver>-macos-x64.bin`、`svc-<ver>-macos-arm64.bin` | `.dmg` |
| Linux x64 / arm64 | `svc-<ver>-linux-<arch>-22`（WebKit 4.0）、`svc-<ver>-linux-<arch>-24`（WebKit 4.1） | `.deb`、`.rpm`（两种 ABI 都有）、另一 ABI 的裸二进制 |

> macOS 自更新用 `.bin`（裸二进制），因为 `ApplyUpdate` 替换的是 `.app` bundle 内的二进制，不是 bundle 本身。`.dmg` 仅用于手动安装。

> Linux 每个 WebKit ABI 各出一份裸二进制：`-22` 链接 webkit2gtk-4.0（Ubuntu 22.04），`-24` 链接 webkit2gtk-4.1（Ubuntu 24.04 已移除 4.0）。更新器读取 `/proc/self/maps` 确认当前进程实际加载的是哪个库，再选对应变体——不能只看系统装了什么，因为 Fedora 两个都装。拆分前的 release 只有不带后缀的名字（4.0），4.0 安装仍可正常更新；4.1 安装回滚到拆分前的 release 会被拒绝，而不是塞一个跑不起来的二进制。

## 代码签名政策（Code signing policy）

免费代码签名由 [SignPath.io](https://about.signpath.io) 提供，证书来自 [SignPath Foundation](https://signpath.org)。

**签了什么。** 每个 Windows 发布资产——自更新可执行文件与 NSIS 安装包，x64 与 arm64 两种架构——都带有 SignPath Foundation 证书的 Authenticode 签名。发布流水线为每个架构提交一次签名请求并等待；维护者在 SignPath 网页界面上人工批准每一次请求之后二进制才会被签名，因此没有任何发布资产是未经人工决定就签出去的。macOS 与 Linux 资产不做 CA 签名：macOS 二进制以 ad-hoc 签名出厂（见[安装](#安装)），且每个 release 都附 `sha256sums.txt`，应用内更新器在任何平台上替换二进制之前都会先校验它。

**团队角色。**

- 提交者与评审者（Committers and reviewers）：[mose-x](https://github.com/mose-x)——仓库所有者；所有改动都通过 pull request 合入，且 CI 检查必须通过。
- 批准者（Approvers）：[mose-x](https://github.com/mose-x)——同一位所有者批准每一次 SignPath 签名请求。

**隐私政策。** 除非用户或安装、运行本程序的人明确要求，本程序不会向任何其他联网系统传输任何信息。SVC 主动发起的网络流量仅限于你所请求的内容：SDK 版本列表与下载发往该 SDK 的下载端点（或你配置的镜像/代理），`svc self check` 与设置页的「检查更新」按钮查询 GitHub Releases API，`svc settings check-proxy` 只探测你传入的 URL。没有遥测、没有统计、没有后台上报：启动时和定时任务里都不会拉取任何东西，后台的版本列表刷新只作为你执行的那次 `svc versions` 的一部分运行。

## 文档

- [docs/adding-an-sdk.md](docs/adding-an-sdk.md) — 新增一个 SDK：`registry.json` 条目、backend 种类、还要改哪些地方，以及盯着你的守卫测试
- [docs/mdm-install.md](docs/mdm-install.md) — MDM 纳管 Mac 上安装 SVC（给 IT 的白名单信息与本地打包流程）
- [CONTRIBUTING.ZH_CN.md](CONTRIBUTING.ZH_CN.md) — 开发环境、一个改动要满足的规则、发布流程

## 贡献

欢迎提 issue 和 PR。[CONTRIBUTING.ZH_CN.md](CONTRIBUTING.ZH_CN.md) 里有开发环境搭建、一个改动合入前要满足的条件（测试、双语文案与文档对齐、提交信息格式），以及发布流程。

## License

MIT License
