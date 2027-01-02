# 新增一个 SDK / Adding a new SDK

本文说明给 SVC 加一个新 SDK 要改哪些文件、按什么顺序改，以及哪些守卫测试会盯着你。
This document lists what has to change — and in which order — to add a new SDK to SVC, and which guard tests will hold you to it.

## 先判断：只改数据，还是要写 Go？ / First: data only, or does it need Go?

- 只要「版本列表怎么取、每个平台的下载 URL 怎么拼」能描述成下面 8 种 backend 之一，就**只改数据**：`internal/sdk/registry.json` 里加一条，不写 Go fetcher。
  If the version list and the per-platform download URL fit one of the 8 backend kinds below, the change is **data only**: one entry in `internal/sdk/registry.json`, no Go fetcher.
- feed 的结构是新的（8 种都套不上）→ 在 `internal/sdk/backend*.go` 加一个 kind（或给 `BackendSpec` 加字段），并在 `backend_test.go` 用 fixture 钉住。
  If the feed has a new shape none of the 7 kinds covers → add a kind (or a `BackendSpec` field) in `internal/sdk/backend*.go`, pinned by a fixture in `backend_test.go`.
- 安装/切换后需要特殊处理（目前只有 Rust 的 layout healer 是这种）→ 在 `registry.go` 的 `concreteFetchers` 里注册一个 Go 构造器。
  If the SDK needs Go-only behaviour after install/switch (today only Rust's layout healer does) → register a Go constructor in `concreteFetchers` (`internal/sdk/registry.go`).

## 第 1 步：`internal/sdk/registry.json` / Step 1: `internal/sdk/registry.json`

在 `sdks` 下加一条 `"<id>": { … }`，并把这个 id 放进 `categories` 里某个分类的 `sdks` 数组（`categories` 的拼接顺序就是展示顺序）。

Add `"<id>": { … }` under `sdks`, and list the id in one category's `sdks` array (the concatenation of the categories **is** the display order).

| 字段 / Field         | 必填 / Required | 说明 / Meaning                                                                                                                                                                                                                                                                               |
| -------------------- | --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `displayName`        | ✓               | 人类可读名，语言无关（`Node.js`、`.NET` 这样是名字不是句子）/ the human-readable, language-neutral name                                                                                                                                                                                      |
| `color`              | ✓               | 标识色 `#rrggbb`，**六位**（前端自己拼 alpha，三位会静默错色）/ identity colour, **six** hex digits (the UI appends its own alpha)                                                                                                                                                           |
| `endpoint`           | ✓               | 默认下载端点，必须 `https://…` / default download endpoint, must be `https://…`                                                                                                                                                                                                              |
| `layout.binDirs`     | ✓               | 相对版本根的 bin 目录，按优先级；`""` 表示根本身。每个平台 map 都必须有 `default` key，另可写 `windows`/`darwin`/`linux` 覆盖 / bin dirs relative to the version root, in priority order; `""` is the root. Every per-GOOS map must carry `default`; `windows`/`darwin`/`linux` may override |
| `layout.env`         |                 | 变量名 → 相对版本根的路径（`""`=根），如 `JAVA_HOME` / variable → path relative to the root (`""` is the root)                                                                                                                                                                               |
| `layout.verify`      | ✓               | 必须有 `default`：`{"command": "...", "args": [...]}` 用来验证安装成功 / `default` is mandatory: the command that proves an install works                                                                                                                                                    |
| `layout.stripTopDir` | ✓               | 必须有 `default`：解包时是否剥掉唯一的顶层目录 / `default` is mandatory: strip the archive's single top-level directory?                                                                                                                                                                     |
| `globalToolDirs`     |                 | 该 SDK 的安装器写到版本树之外的全局工具目录（如 `GOPATH/bin`）/ user-global tool dirs the SDK's own installer writes outside the version tree                                                                                                                                                |
| `backend`            |                 | 抓取规格，见第 2 步；没有就靠 Go fetcher / the fetch spec (step 2); omit only when a Go fetcher exists                                                                                                                                                                                       |
| `supportedPlatforms` |                 | 该 SDK 有预编译包的 `goos/goarch` 列表（取值见 `sdk.AllPlatforms`）；省略 = 六个平台全支持。只有 protoc 需要（没有 windows/arm64）→ 安装与版本列表都会用 `platform-unsupported` 拒绝 / the combos the SDK ships prebuilt binaries for; empty = all six |
| `prerequisites`      |                 | 必须先装好的 SDK id 列表（如 sbt、Kotlin 要 `jdk`）；安装时缺了就用 `need-sdk` 拒绝 / SDK ids that must be installed or runnable on PATH first |
| `rawBinary`          |                 | `true` = 下载下来就是可执行文件本身（kubectl），不解压：安装器把它放进版本目录并置可执行位 / the download IS the executable, not an archive |

## 第 2 步：选一个 backend kind / Step 2: pick a backend kind

| kind                 | 读取什么 / What it reads                                                                                    | 关键字段 / Key fields                                                                                                                                                                                                                                            | 现有使用者 / Used by                |
| -------------------- | ----------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------- |
| `json-index`         | JSON 记录列表：数组，或对象里包一层（`recordsField`）/ a JSON array of records, or one wrapped in an object | `url`、`versionField`、`dateField`、`ltsField`、`ltsEvenMajor`、`majorField`、`recordsField`、`require`/`exclude`、`downloadUrlField` 或 `urlTemplate`+`platforms`、`assetArrayField`+`assetMatch`（嵌套资产）/ nested per-platform assets                       | nodejs, go, gradle, dotnet, flutter |
| `json-object-index`  | JSON 对象按版本号作 key（可藏在 `versionsField` 下）；每个值就是一条 `json-index` 记录 / a JSON object keyed by version (optionally under `versionsField`) whose values are json-index records | `url`、`versionsField`、`dateField`、`versionSkipContains`；平台资产两种形态：`assetArrayField`+`assetMatch`+`assetNameField`（terraform 的 `builds[]`）或 `platforms`+`assetURLField`（zig 的 `"x86_64-linux": {tarball, shasum}`，校验和字段是 `assetChecksumField`）。版本 = key，非版本 key（`master`）自动跳过 | terraform, zig |
| `github-releases`    | GitHub Releases 的 tag 与资产 / release tags and assets                                                     | `repos`（`default` 必填，可按 GOOS 换 repo）、`tagPrefixes`、`tagCutAt`、`minParts`、`targets`、`assetSuffixes`（按优先级，可写 `{{target}}` 与 `{{version}}` 精确点名：`kotlin-compiler-{{version}}.zip`）、`assetRegex`+`assetSuffix`、`pages`/`perPage`/`concurrentPages`、`dateFromPublished`、`includePrereleases`、`checksumSidecarSuffix`、无资产的 repo 用 `urlTemplate`+`platforms` 拼下载地址（kubectl） | python, rust, ruby, perl, php, protoc, sbt, kotlin, kubectl |
| `html-listing`       | Apache 风格目录页（链接文本 = 版本）/ an Apache-style directory index                                       | `url`、`selector`、`trimSuffix`、`excludeNames`/`excludeContains`、`minMajor`                                                                                                                                                                                    | maven                               |
| `regex-listing`      | 在原始页面里用正则抠版本 / regex over the raw body                                                          | `regex`、`versionGroup`、`urlTemplate`（`{{g2}}` 取第二个捕获组）/ `{{g2}}` is the second capture group                                                                                                                                                          | php（Windows override）             |
| `gcs-prefix-list`    | GCS JSON 列表的 `prefixes` / a GCS JSON listing                                                             | `urlTemplate`、`prefixesField`、`pageTokenField`、`versionSegment`、`prefixSkip`、`maxPages`                                                                                                                                                                     | dart                                |
| `adoptium`           | Adoptium API：major 列表 → 每个 major 的资产 / Adoptium's two-level API                                     | `url`、`majorURLTemplate`                                                                                                                                                                                                                                        | jdk                                 |
| `android-repository` | Android 的 repository XML / the Android repository XML                                                      | `url`、`pathPrefix`、`urlPrefix`、`platforms`（`goos/goarch` → `{platform, os}`）                                                                                                                                                                                | android                             |

公共字段：`mirrorHost`/`mirrorHosts`（自定义 endpoint 要替换的主机名）、`overrides`（按 GOOS 整段覆盖，如 perl/php 的 Windows feed）、`warnings`（`"goos/goarch"` → 一次性日志，如「Windows arm64 装 x64 走转译」）、`urlTemplate` + `fileNameTemplate`（占位符 `{{version}}` `{{platform}}` `{{ext}}` `{{os}}` `{{arch}}` `{{target}}` `{{asset}}` `{{base}}`）。

Shared fields: `mirrorHost`/`mirrorHosts`, `overrides` (a whole per-GOOS spec — Perl/PHP's Windows feed), `warnings` (one-time log per `goos/goarch`), `urlTemplate` + `fileNameTemplate` (placeholders `{{version}}` `{{platform}}` `{{ext}}` `{{os}}` `{{arch}}` `{{target}}` `{{asset}}` `{{base}}`).

示意（字段以真实 feed 为准，别照抄数值）/ Sketch (fields as the real feed requires — do not copy the values):

```json
"deno": {
  "displayName": "Deno",
  "color": "#70FFAF",
  "endpoint": "https://github.com",
  "layout": {
    "binDirs": { "default": [""] },
    "env": { "default": { "DENO_INSTALL": "" } },
    "verify": { "default": { "command": "deno", "args": ["--version"] } },
    "stripTopDir": { "default": false }
  },
  "backend": {
    "kind": "github-releases",
    "repos": { "default": "denoland/deno" },
    "tagPrefixes": ["v"],
    "dateFromPublished": true,
    "targets": { "linux/amd64": "x86_64-unknown-linux-gnu", "darwin/arm64": "aarch64-apple-darwin" },
    "assetSuffixes": { "default": ["-{{target}}.zip"] }
  }
}
```

## 第 3 步：Go 侧还要改什么 / Step 3: the Go side

- `internal/sdk/types.go`：加 `SdkType` 常量（`catalog_test.go` 的 `TestEverySdkConstantHasACatalogEntry` 要求每个常量在 `registry.json` 有条目；反过来 registry 有而常量没有不会报错，但惯例是加）。
  `internal/sdk/types.go`: add the `SdkType` constant (`TestEverySdkConstantHasACatalogEntry` requires every constant to have a registry entry; an entry without a constant is not an error, but add one anyway).
- 新 kind / 新字段：`BackendSpec` 加字段（`backend.go`）→ `FetchRemoteVersions` 的 kind 分派（`backend.go`）→ `validateBackend`（`catalog.go`）→ `backend_test.go` fixture。
  New kind / field: add it to `BackendSpec` (`backend.go`), to the kind dispatch in `FetchRemoteVersions`, to `validateBackend` (`catalog.go`), and pin it with a fixture in `backend_test.go`.
- 需要 Go 专有行为才注册 `concreteFetchers`（`registry.go`，目前只有 Rust）。「哪一版是 LTS」「哪个平台用哪个资产」这类事实都放数据里，别写回 Go。
  Only register in `concreteFetchers` when Go-only behaviour is truly needed (today only Rust). Facts like "which version is LTS" or "which asset per platform" belong in the data.

## 第 4 步：前端 / Step 4: the frontend

- `frontend/src/types/sdk.ts` 的 `SdkType` 联合类型加新 id。
  Add the new id to the `SdkType` union in `frontend/src/types/sdk.ts`.
- `frontend/src/constants/sdk.ts` **不用改**：`sdkColors` / `sdkDisplayNames` / `SDK_CATEGORIES` 全部从 `registry.json` 派生，手写第二份会被 `TestFrontendDerivesItsSdkMapsFromTheRegistry` 拦下。
  `frontend/src/constants/sdk.ts` needs **no change**: it derives colours, display names and categories from `registry.json`; a second copy fails `TestFrontendDerivesItsSdkMapsFromTheRegistry`.
- 新开分类 → `frontend/src/i18n/zh.json` 与 `en.json` 的 `categories.<key>` 都要加（双语守卫会卡）。
  A new category needs `categories.<key>` in **both** `frontend/src/i18n/zh.json` and `en.json`.

## 第 5 步：文档与计数守卫 / Step 5: docs and the count guards

`internal/cli/readme_test.go` 的 `TestReadmesStateTheRealSdkCount` 会把 README 的 SDK 数量与名单卡到 `sdk.AllSdkTypes()`：

`TestReadmesStateTheRealSdkCount` in `internal/cli/readme_test.go` pins the README's SDK count and name list to `sdk.AllSdkTypes()`:

- `README.md`：`- **N SDKs Supported**: <全部 displayName 逗号分隔>` 这一行，以及对比表行 `| Unified SDK management (N types) |`
- `README.ZH_CN.md`：`- **支持 N 种 SDK**：<同上>`，以及 `| SDK 统一管理（N 种） |`

## 第 6 步：验证 / Step 6: verification

```bash
go test ./internal/sdk/... ./internal/cli/...   # catalog / backend / README / skill guards
go vet ./... && go build ./...
cd frontend && npm run lint && npm run build
go test ./...                                    # full unit suite
go test -tags e2e ./e2e/                         # real binary (needs frontend/dist)
```

真网冒烟（用刚构出来的二进制）：`svc versions <id>`、`svc url <id> <ver>`（六个平台各看一次）、`svc install <id> <ver> --yes`、`svc current <id>`、`svc list`。

Real-network smoke test with the binary you just built: `svc versions <id>`, `svc url <id> <ver>` (once per platform), `svc install <id> <ver> --yes`, `svc current <id>`, `svc list`.

## 踩过的坑 / Pitfalls

- `layout` 的四个 per-GOOS map 都必须有 `default` key，其他 key 只能是 `windows`/`darwin`/`linux`——拼错会直接报错。
  All four per-GOOS maps in `layout` must carry `default`, and the only other allowed keys are `windows`/`darwin`/`linux` — a typo fails loudly.
- `endpoint` 必须 `https://`；`color` 必须六位 hex；mirror 的 key 是 hostname、value 必须 `https://`。
  `endpoint` must be `https://`; `color` must be six hex digits; mirror keys are hostnames and values must be `https://`.
- 一个 SDK 必须恰好属于一个 category：`sdks` 里有而 `categories` 没列（或在两个分类里）都会在加载时报错。
  An SDK must belong to exactly one category: missing from `categories`, or listed twice, fails catalog load.
- `regex-listing` 与 `assetArrayField`/`assetField`/`recordsField` 模式由解析器自己填好了 `{{g2}}`/`{{asset}}`，后续的模板重渲染会覆盖它们——加新 kind 时记得同样跳过。
  `regex-listing` and the `assetArrayField`/`assetField`/`recordsField` modes have their parser fill `{{g2}}`/`{{asset}}`; the post-parse template re-render would clobber them — a new kind must skip it the same way.
- `github-releases` 只有在 spec 真的用到 `{{target}}`/`{{suffix}}`/`{{platform}}` 时才要求 `targets` 覆盖当前平台（`specNeedsTarget`）。
  `github-releases` only requires `targets` to cover the host when the spec really uses `{{target}}`/`{{suffix}}`/`{{platform}}` (`specNeedsTarget`).
- `overrides` 是按字段合并的，零值不会被写进基础 spec——所以没法用 override 把某字段显式清空。
  `overrides` merge field-by-field and zero values are skipped — an override cannot explicitly blank a field.
- 目前没有 `SupportedPlatforms()` / `Prerequisites()` / `CommandInstall()` 这类接口：只在某平台存在的 SDK（如 MinGW 只 Windows）、需要装前依赖的（sbt/Kotlin 要 JDK）、走系统安装器的（Swift 的 .pkg/.exe）都要先补接口或后端分支，见根目录的 `svc-todo.md`（不进仓库）。
  There is no `SupportedPlatforms()` / `Prerequisites()` / `CommandInstall()` yet: a Windows-only SDK (MinGW), one needing a prerequisite (sbt/Kotlin need a JDK) or one installed by a system installer (Swift's .pkg/.exe) first needs that extension or a backend branch — see `svc-todo.md` (not tracked in the repo).
