# 为 SVC 贡献代码

[English](CONTRIBUTING.md)

感谢你对 SVC 的关注。这份文档讲三件事：开发环境怎么搭、一个改动要满足哪些规则才能合入、以及发布流程。面向用户的文档在 [README.ZH_CN.md](README.ZH_CN.md)，打包脚本的说明在 [scripts/README.md](scripts/README.md)，MDM 纳管 Mac 的安装说明在 [docs/mdm-install.md](docs/mdm-install.md)。

## 提 Issue

- **Bug**：请给出操作系统与架构、SVC 版本（`svc --version`）、安装方式（`.dmg` / `.deb` / `.rpm` / NSIS 安装器 / Homebrew / 自更新）、你执行了什么、实际发生了什么，以及 `~/.svc/logs/` 里相关的几行。附上 `svc doctor` 的输出更好。
- **功能请求**：说明你想达成什么目的，而不只是你想到的实现方式。

## 开发环境

### 前置条件

- Go 1.25+
- Node.js 18+
- Wails CLI v2：`go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- 仅 Linux：`libgtk-3-dev libwebkit2gtk-4.0-dev libayatana-appindicator3-dev librsvg2-dev`
- 如果要跑打包脚本，还需要 `jq`
- 在仓库根目录跑一次 `npm install`：装的是 git hook 做格式检查所用的、被钉住版本的 prettier。`package.json` 里是精确版本号，因此根目录的 `npx prettier` 不会漂到一个与已提交文件意见不合的新格式化器。应用自身的依赖在 `frontend/`。

### 运行与构建

```bash
wails dev            # 带热重载的开发窗口
wails build          # 当前平台
wails build -o svc   # 自定义产物名
```

Wails v2 不能交叉编译 Linux（CGO 链接 webkit2gtk/gtk），所以 Linux ARM64 需要原生机器；Windows ARM64 和 macOS ARM64 可以在 amd64 上交叉编译，因为两者都不用 CGO。Linux 上窗口需要 X11 显示——纯 Wayland 会话下请走 XWayland（`GDK_BACKEND=x11`）。

`scripts/build-windows.sh`、`scripts/build-macos.sh`、`scripts/build-linux.sh` 就是 CI 发布 release 时用的那几个脚本，所以在本地跑一遍能得到同样的产物。前置条件和各平台行为见 [scripts/README.md](scripts/README.md)。

### 代码放在哪

- **根包只允许**有 `main.go`（入口装配）和 `i18n_embed.go` + `i18n_embed_test.go`（`go:embed` 胶水）。embed 够不到自己所在目录树之外的文件，而 `frontend/` 和 `about.json` 就在仓库根目录，所以这三个文件物理上搬不走。其余每一个 Go 文件都属于 `internal/<pkg>`，紧挨着它服务的那个包——新加的根目录 `.go` 文件会被 `internal/packaging/repo_layout_test.go` 按名字拦下来。
- `internal/gui` 是 Wails 绑定门面，`internal/cli` 是命令树，`internal/sdk` 是各 SDK 的版本获取与安装逻辑，`internal/shim` + `internal/shimmanager` 是 shim 执行器与其安装，`internal/update` 是自更新。
- `frontend/` 是 React + TypeScript 应用。`frontend/src/i18n/en.json` 与 `zh.json` 是**唯一**的文案目录：CLI 读的就是这两个文件，因此不存在第二份需要同步的副本。
- `internal/sdk/registry.json` 是「一个 SDK 是什么」的**唯一**来源：标识符、显示名、标识色、分类、默认端点与安装布局（bin 目录、环境变量、验证命令、是否剥掉压缩包顶层目录）与全局工具目录。Go 侧通过 `internal/sdk/catalog.go` 嵌入它；`frontend/src/constants/sdk.ts` 从同一个文件派生自己的映射。新增 SDK 从这里开始——分步指南见 [docs/adding-an-sdk.md](docs/adding-an-sdk.md)——任何一侧留下第二份副本都会被 `internal/sdk/catalog_test.go` 拦下来。带 `backend` 块（`json-index`、`html-listing`、`regex-listing`、`gcs-prefix-list`、`github-releases`、`adoptium` 或 `android-repository`）的条目由 `internal/sdk/backend.go` 的通用 fetcher 抓取，完全不需要 Go 代码；`registry.go` 的 `concreteFetchers` 表列出解析逻辑仍在 Go 里的 SDK（目前只有 Rust，且只为它的 layout healer）。

## 一个改动要满足的规则

### 测试是硬性要求

每个新函数、每个 bug 修复、每次行为变更都要带测试，覆盖正常路径、边界情况和错误路径，以 `*_test.go` 的形式放在代码旁边。

- 涉及文件系统的测试用 `t.TempDir()` 和一个假的 SVC home（`config.Config{}.SetHomeDir(dir)`，再 `cfg.SetSvcDir(dir)`）。**测试里绝不能碰真实的 `~/.svc/`。**
- 代码在哪区分平台，测试就在哪区分平台（`.exe` 与裸名、硬链接与 `.cmd` 包装），这样三个 CI 操作系统上都能过。
- 与架构相关的逻辑要抽成接收 `(goos, goarch string)` 的纯函数，于是 6 种平台组合在任何一台机器上都可测。
- 改 shell 脚本至少要做语法检查（`bash -n`），并保持 LF 行尾（`.gitattributes` 已强制）。
- 端到端套件（`go test -tags e2e ./e2e/...`）会编译出真实二进制，对着一次性的 HOME 驱动它：真实的 shim、真实的 shell rc 编辑、真实的 argv[0] 分发、真实的跨进程锁。单元测试是**有意**注入这些缝的，所以只在跨进程时才暴露的问题归那里管。三个 CI 系统都跑。
- 只改代码不改测试的 PR 不会被合并。

### 推之前

```bash
gofmt -w .
go vet ./...
go build ./...
go test ./...
cd frontend && npm run lint && npm run build
go test -tags e2e ./e2e/...   # 依赖 frontend/dist，先把前端构建出来
```

### 双语文案对齐

每一条用户可见的文案都要同时进**两个**目录（`frontend/src/i18n/en.json` 和 `zh.json`），CLI 的帮助、参数说明和错误文案也一样——CLI 在构建命令树之前就把目录解析好了。漂移有守卫测试兜着，所以漏掉的 key 会在 CI 里暴露，而不是在某个人的终端里。

### 文档对齐

- 新增或改动的 CLI 命令，要在 `README.md` 和 `README.ZH_CN.md` **两份**的命令行章节里都写清楚。`internal/cli/readme_test.go` 会走一遍真实命令树，两份都写了才放行；它同时钉住全局参数表、退出码表、SDK 数量和 legacy 调用形式。
- 两份 README 的结构保持平行，两份 CONTRIBUTING 也一样（`internal/packaging/contributing_test.go`）。
- 维护者的发布运维写在**这里**，不要写进 README：README 是给用 SVC 和构建 SVC 的人看的，这份文件是给发版的人看的。

### 提交信息

- Conventional Commits：`feat: …`、`fix(scope): …`、`docs: …`、`test: …`、`refactor: …`、`chore: …`
- 主题只用 ASCII、不超过 100 字符，整条信息不超过 200 字符，不带任何工具或署名尾巴。
- Git hooks 来自 [mose-x/code-hooks](https://github.com/mose-x/code-hooks)：`pre-commit`（身份 + 各语言 fmt/lint）、`commit-msg`（上面那些信息规则）、`pre-push`（分支、身份和附注 tag 校验）。CI 的 `commit-lint` 复用的正是同一个仓库，所以它是 `--no-verify` 唯一绕不过的一层——不要用 `--no-verify`，去修根因。
- **一个 commit 只放一种语言。** hooks 会把每种语言的格式化工具跑遍所有 staged 文件，所以 Go 和 Markdown 混在一个 commit 里会被拒；拆成文档 commit 和代码 commit。

### Pull Request

从 `main` 切分支，PR 也开向 `main`。所有检查必须全绿——`fmt + vet`、`test (ubuntu-latest)`、`test (windows-latest)`、`test (macos-latest)`、`commit-lint`。合入方式是 squash merge。

GitHub 的 macOS runner 偶尔会把排队太久的 job 判成 cancelled。这会让某个必需检查停在 `cancelled`，既挡住合并又无法强行绕过；再推一个 commit（空 commit 就够）即可重新触发 workflow。

## 发布流程（维护者）

CI 全自动——tag 就是唯一的触发器：

```bash
git tag -a v1.2.3 -m "Release v1.2.3"
git push origin v1.2.3
```

随后 [.github/workflows/build.yml](.github/workflows/build.yml) 会构建全部 6 个目标（Windows x64/arm64、macOS x64/arm64、Linux x64/arm64），对每个 `svc-*` 产物生成 `sha256sums.txt`，并发布一个**非草稿**的 GitHub Release（带自动生成的 release notes）——于是 `/releases/latest` 立刻可解析，应用内更新器马上就能看到这个版本。

推 tag 之前值得知道的几件事：

- **版本号取自 tag**（`refs/tags/v1.2.3` → `1.2.3`）。`workflow_dispatch` 触发时没有 tag，构建出来的版本是 `0.0.0-dev`，且什么都不发布：release job 只在 tag ref 上运行。
- **预发布 tag**：带 `-rc`、`-beta`、`-alpha`、`-pre` 或 `-dev` 的 tag 会被发布为 GitHub pre-release，因此不会进入 `releases/latest`。客户端对应的保险是 `internal/update/update.go` 里那个「只认数字和点」的过滤器，所以老版本同样不会被推 rc。
- **Linux 同时出两个 WebKit ABI**：`-22` 链接 webkit2gtk-4.0（在 `ubuntu-22.04` 上构建），`-24` 链接 webkit2gtk-4.1（在 `ubuntu-24.04` 上加 `-tags webkit2_41` 构建；24.04 已移除 4.0）。`.deb` 与 `.rpm` 都跟随这个拆分（deb 用 `-22`/`-24`，rpm 用 `-40`/`-41`，依赖分别为 `webkit2gtk3` 与 `webkit2gtk4.1`）：Fedora 42+ 只有 4.1，单一 4.0 rpm 在那里装得上却起不来。release 步骤里的产物 glob 是**有意排序**的——拆分之前的更新器会取匹配自己架构的*第一个* Linux 裸产物，所以 `-22` 必须排在 `-24` 前面。后缀请保持数字形式。
- **macOS 签名按架构分叉**：amd64 会扒掉 ad-hoc 签名（未签名 + 带隔离仍然给「右键 → 打开」旁路，而 ad-hoc + 带隔离会被判成「已损坏」且完全没有旁路）；arm64 保留 ad-hoc 签名，因为内核拒绝 exec 一个不带签名的 arm64 Mach-O。要真正签名就设置 `SVC_CODESIGN_IDENTITY`——Developer ID 加公证是严格 MDM 策略唯一接受的组合，详见 [docs/mdm-install.md](docs/mdm-install.md)。
- **产物名是契约**：`svc-<ver>-<os>-<arch><ext>`，其中 `runtime.GOOS` 的 `darwin` 映射成 `macos`，`runtime.GOARCH` 的 `amd64` 映射成 `x64`。各平台自更新取哪个产物、又有意跳过哪些，README 的[自动更新机制](README.ZH_CN.md#自动更新机制)一章有表格。
- **Homebrew**：cask 位于 [mose-x/homebrew-tap](https://github.com/mose-x/homebrew-tap)，那边的定时任务每天按已发布的 release 资源重写版本号并重算全部 `sha256`——所以发版不需要手工改 tap。不要把 cask 副本提交进本仓库：它的哈希只有在产物发布之后才存在，副本只会过期，而且 `internal/cli/readme_test.go` 一旦发现它回来就会失败。
- **tag 打错了**：在服务端把 release 和 tag 一起删掉（`gh release delete v1.2.3 --cleanup-tag`），再对着目标 commit 重新打 tag。`git push --delete` 和 force-push 都会被 `pre-push` hook 拒绝，所以这一步要走 GitHub API。
- **同一 ref 上的构建串行执行，且不会被中途取消**——把一次发布构建掐断比让它跑完更糟。
- **committed 的版本源是 dev 哨兵而不是发布号**：`about.json` 为 `0.0.0-dev`、`wails.json` 为 `0.0.0`、`winres/winres.json` 为 `0.0.0.0`。打包脚本把 tag 的版本戳进这三处并在退出时还原，因此裸 `go build` / `wails build` 会自报 dev 构建，而不是报一个烂掉的发布号（后者曾触发 agent skill 的「低于 3.0.0 就停」规则）。若有人把真版本 commit 回来，`internal/packaging/version_source_test.go` 会失败。

### Windows 代码签名（SignPath）

Windows 发布资产通过 [SignPath Foundation](https://signpath.org) 做 Authenticode 签名，前提是且仅是仓库里配了流水线所门控的两项设置：`SIGNPATH_ORGANIZATION_ID` 变量与 `SIGNPATH_API_TOKEN` secret。缺了它们，`build.yml` 照旧发布未签名的 Windows 资产，因此 fork 或演练永远不会因为缺 secret 而失败。

一次性配置（维护者）：

1. 到 [signpath.org/apply](https://signpath.org/apply) 申请；他们条款要核对的正是 README 的「代码签名政策」一节。
2. 在 SignPath 组织里创建项目，把 [.signpath/artifact-configuration.xml](.signpath/artifact-configuration.xml) 贴成它的 artifact configuration，并创建 `release-signing` 策略（人工批准）与用于演练的 `test-signing` 策略。
3. 创建 API token，存为 `SIGNPATH_API_TOKEN` secret，组织 id 存为 `SIGNPATH_ORGANIZATION_ID` 变量。若项目将来改名，`SIGNPATH_PROJECT_SLUG` / `SIGNPATH_SIGNING_POLICY` 可覆盖默认值（`svc` / `release-signing`）。

每次发布：Windows job 把 `app/` 与 `installer/` 打进 `signpath-unsigned.zip`，为每个架构提交一次签名请求并最多等一小时；维护者在 SignPath 界面批准后，签好名的二进制替换 `build/bin` 里的未签名件，release job 发布（并计算校验和）签名后的资产。该 job 会用 `Get-AuthenticodeSignature` 校验每个签过的 exe，非 `Valid` 直接让构建失败，因此「静默未签名」的 release 发不出去。

## License

贡献即表示你同意，你的贡献将按 [MIT License](LICENSE) 授权。
