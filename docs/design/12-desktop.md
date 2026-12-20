# 12 · 桌面版方案（Tauri + 内置 Go 后端）

> 状态：已按架构评审第 1 轮意见修订。工程位于 `desktop/`，构建流水线见 `.github/workflows/build-desktop.yml`。首版不做代码签名与公证，只输出未签名安装包。

## 1. 背景与目标

朝夕当前以 Docker 单容器交付（见 [07-deployment](07-deployment.md)）：Go 服务内嵌 Vue 构建产物，SQLite 与媒体落在 `/data`。桌面版要把这套前后端整体装进一个 Tauri 应用，用户安装后直接双击使用，不再依赖 Docker、WSL 或手工启动服务。

目标效果对齐 mybooks 桌面版：

- 安装包自带 Go 后端与内嵌前端，启动时由 Tauri 壳拉起后端子进程，窗口加载本机服务页面。
- 首次启动有本地设置页，确认数据目录、端口、局域网访问与开机自启；家庭初始化完成前仅监听本机，完成后按局域网开关自动切换。
- 托盘常驻、单实例、关闭窗口收进托盘、托盘可重启服务与打开浏览器/数据目录；托盘不可用时关闭窗口直接退出。
- 后端异常退出或健康探针连续失败时自动重启。
- 数据目录结构与 Docker 的 `/data` 完全一致，可直接复制迁移。
- GitHub Actions 一次构建产出 Windows、macOS、Linux 安装包。

与现有 `apps/` 的关系：

| 目录 | 形态 | 场景 |
|---|---|---|
| `apps/` | 远程壳，加载用户填写的服务器地址 | 手机/平板或连接已有服务器的桌面端 |
| `desktop/` | 自包含桌面应用，内置 Go 后端 | 单机使用、从 Docker 迁移、不想维护容器的家庭 |

两者互不替代，`apps/` 保持现状。

## 2. 需求与约束

| 项 | 内容 |
|---|---|
| 目标平台 | macOS arm64（`.dmg`）、Windows x64（NSIS `.exe`）、Linux x64（`.deb`、`.AppImage`） |
| 运行依赖 | 不依赖 Docker、WSL、Node、Python；后端为纯 Go 静态单二进制 |
| 前后端封装 | Vue 构建产物内嵌进 Go 二进制，Go 二进制作为 Tauri sidecar 随安装包分发 |
| 数据目录 | 与 Docker `/data` 同构：`db/moments.db`、`media/`、`photo_album/`、`logs/`、`session_secret` 等 |
| 前端改造 | 桌面构建通过 `DESKTOP_BUILD=1` 关闭 PWA 注册，仅通过注入脚本清理残留缓存与补充桌面快捷键 |
| 签名 | 首版不签名、不公证；macOS 首次打开需右键「打开」 |
| 网络 | 家庭初始化完成前仅监听 `127.0.0.1`；初始化完成后默认开放局域网（`0.0.0.0`），托盘可关闭 |
| 升级/卸载 | 升级与卸载不删除数据目录 |

## 3. 现状分析与复用性

现有实现已经具备桌面化所需的大部分基础：

| 现状 | 桌面版复用方式 |
|---|---|
| Go 服务同时提供 `/api/v1` 与静态资源（`internal/webui/static`） | 桌面版不改结构，sidecar 仍是同一个 `cmd/server` 二进制 |
| `api/client.ts` 使用相对路径 `/api/v1`，`createWebHistory()` | WebView 加载 `http://127.0.0.1:<port>/`，同源请求与 SPA fallback 原样可用 |
| `/healthz`、`/readyz` 就绪端点 | Tauri 壳用 `/readyz` 判断后端是否可加载页面 |
| 收到 `SIGTERM` 优雅关闭，SQLite WAL | 退出时先发 `SIGTERM`，超时再强杀 |
| 未设置 `MYMOMENTS_SESSION_SECRET` 时自动生成并持久化到 `data/session_secret` | 桌面版无需额外注入会话密钥 |
| `internal/webui` 内嵌前端产物 | 桌面构建时把 `web/dist` 复制进 `internal/webui/static` 再编译 Go |
| `apps/` 已有 Tauri v2 壳与未签名打包经验 | 复用 Tauri v2 依赖版本、图标资源与未签名产物说明 |

需要适配的差异：

1. **版本号来源**：原实现读取根路径 `/version.txt`（Docker 构建时写入）。桌面版改为优先读取 `MYMOMENTS_VERSION` 环境变量，Tauri 壳启动 sidecar 时传入应用版本；`/version.txt` 作为兜底保留。
2. **进程守护**：Docker 下由 supervisord 拉起与重启 Go 进程；桌面版由 Tauri 壳承担拉起、健康检查、失败重启与退出清理。
3. **数据目录权限**：Docker 启动脚本负责 `chown`；桌面版数据目录归当前用户，由壳创建目录并直接启动后端，无需提权。
4. **Service Worker**：`vite-plugin-pwa` 会在页面中注册 SW，桌面壳内可能缓存旧壳；桌面构建通过 `DESKTOP_BUILD=1` 关闭 PWA 插件，注入脚本只负责注销历史残留与清理 Cache Storage。

## 4. 总体架构

```text
┌──────────────────────────── Tauri 2 桌面壳（Rust）────────────────────────────┐
│  主窗口（系统 WebView）                                                         │
│  ├─ 未配置：加载本地首启向导 desktop/src/index.html                             │
│  └─ 已配置：导航到 http://127.0.0.1:<port>/（Go 服务内嵌的 Vue SPA）             │
│  壳能力                                                                         │
│  ├─ desktop.json 配置读写（数据目录 / 端口 / 局域网 / 开机自启）                  │
│  ├─ 拉起 sidecar `mymoments-backend`，等待 /readyz                              │
│  ├─ 每 5s 健康探针，连续 2 次失败自动重启后端                                     │
│  ├─ 首启门控：家庭初始化完成前仅回环监听，完成后按配置切换局域网                   │
│  ├─ 托盘菜单 / 单实例 / 开机自启 / 关闭到托盘（托盘不可用时关闭即退出） / 退出清理   │
│  └─ 导航拦截：只允许本地服务同源，其余外链交系统浏览器                             │
└───────────────────────────────┬──────────────────────────────────────────────┘
                                │ 子进程 + 环境变量
                                ▼
                `mymoments-backend`（Go 单二进制，Tauri externalBin）
                ├─ HTTP API `/api/v1/*`
                ├─ 内嵌静态资源 `internal/webui/static`
                ├─ SQLite `data/db/moments.db`（WAL）
                └─ 媒体 / 照片墙 / 日志 / 缓存均位于数据目录
```

## 5. 关键技术设计

### 5.1 进程模型与生命周期

| 环节 | 设计 |
|---|---|
| 启动 | 读取 `desktop.json`；未配置或配置损坏时显示首启向导，已配置时拉起 sidecar |
| 端口 | 优先使用配置端口（默认 `8080`）；若被占用则绑定 `:0` 取空闲端口，仅本次运行生效 |
| 监听地址 | 家庭初始化完成前（`/api/v1/bootstrap` 返回 `needsSetup=true`）只绑定 `127.0.0.1:<port>`；初始化完成后若 `lan=true` 自动重启并绑定 `0.0.0.0:<port>`，`lan=false` 始终回环 |
| 就绪判断 | 轮询 `GET /readyz`，返回 200 才导航窗口；超时 60s 或子进程提前退出则报错 |
| 健康监控 | 后台线程每 5s 请求 `/readyz`，连续 2 次失败后重启后端；同时检测家庭初始化状态以切换局域网监听 |
| 关闭窗口 | 托盘可用时拦截 `CloseRequested` 并隐藏到托盘；托盘不可用时直接退出应用并停止后端 |
| 退出应用 | 托盘「退出」或系统退出事件：向子进程发 `SIGTERM`（Windows 用 `taskkill /T /F`），等待 12s 后强杀 |
| 单实例 | `tauri-plugin-single-instance`，再次启动时唤起已有主窗口 |
| 数据目录互斥 | 后端启动时对 `<data_dir>/.moments.lock` 加排他锁，第二个进程报错退出 |
| 开机自启 | `tauri-plugin-autostart`，由 `desktop.json` 的 `autostart` 控制 |

sidecar 启动环境变量：

| 变量 | 值 | 说明 |
|---|---|---|
| `MYMOMENTS_ADDR` | `127.0.0.1:<port>` 或 `0.0.0.0:<port>` | 与局域网开关联动 |
| `MYMOMENTS_DATA_DIR` | 配置的数据目录 | 数据库、媒体、照片墙、缓存根目录 |
| `MYMOMENTS_LOG_DIR` | `<data_dir>/logs` | 服务日志轮转目录 |
| `MYMOMENTS_DEFAULT_TZ` | `Asia/Shanghai` | 与 Docker 默认值一致 |
| `MYMOMENTS_WEATHER_PROVIDER` | `open-meteo` | 与 Docker 默认值一致 |
| `MYMOMENTS_HOUSEHOLD_QUOTA` | `1073741824` | 家庭媒体配额 1 GiB |
| `MYMOMENTS_TRUST_PROXY` | `false` | 桌面直连，不信任代理头 |
| `MYMOMENTS_VERSION` | Tauri 应用版本 | 供 `/api/v1/version` 返回 |

sidecar 路径解析：优先 `MYMOMENTS_BACKEND_EXE`（本地调试），否则取壳可执行文件同目录下的 `mymoments-backend`（Windows 为 `.exe`），找不到时回退到 Tauri 资源目录。Tauri 的 `externalBin` 在 macOS 会放到 `MyMoments.app/Contents/MacOS/`，在 Windows/Linux 与主程序同目录；CI 对安装包内后端做存在性、可执行权限与 `/readyz` 冒烟验证。

### 5.2 配置与数据目录

配置文件：Tauri `app_config_dir` 下的 `desktop.json`。

```json
{
  "dataDir": "/Users/me/Library/Application Support/MyMoments",
  "port": 8080,
  "lan": true,
  "autostart": false
}
```

默认数据目录：

| 平台 | 路径 |
|---|---|
| macOS | `~/Library/Application Support/MyMoments` |
| Windows | `%LOCALAPPDATA%\MyMoments` |
| Linux | `${XDG_DATA_HOME:-~/.local/share}/MyMoments` |

- 配置目录随 Tauri identifier `cn.mymoments.desktop` 变化，数据目录固定在用户目录，与安装位置无关，升级/重装不会换目录。
- `lan` 表示“家庭初始化完成后是否开放局域网”，不是首启监听开关；初始化完成前即使 `lan=true` 也只监听 `127.0.0.1`，完成后自动重启并切换。
- `desktop.json` 解析失败或内容无效时，壳将其重命名为 `desktop.json.corrupt.<时间戳>` 备份，并在首启页显示错误与备份路径，不静默覆盖。
- 保存配置前校验数据目录可创建、可写；不可写时返回明确错误。
- 数据目录互斥：后端启动时持有 `<data_dir>/.moments.lock` 排他锁（Unix `flock` / Windows `LockFileEx`）；同一目录启动第二个后端（桌面版、Docker 或开发实例）会失败并记录 `startup step=data-lock` 日志。
- 调试可用环境变量覆盖：`MYMOMENTS_DATA_DIR`、`MYMOMENTS_PORT`、`MYMOMENTS_BACKEND_EXE`。
- 数据目录布局与 Docker `/data` 一致，从 Docker 迁移时：停容器 → 将卷内 `db/`、`media/`、`photo_album/`、`session_secret` 等复制到桌面数据目录 → 启动桌面版即可，无需改库。

### 5.3 首启向导

本地页面 `desktop/src/index.html`，通过 `window.__TAURI__.core.invoke` 与壳交互：

| 命令 | 作用 |
|---|---|
| `get_bootstrap` | 返回是否已配置、默认/当前数据目录、端口、局域网、开机自启、运行状态与错误 |
| `get_status` | 轮询后端运行状态与错误 |
| `save_setup` | 校验并保存数据目录/端口/局域网/开机自启，随后启动后端 |
| `restart_backend` | 启动失败后重试 |
| `quit_app_command` | 退出应用 |

- 数据目录可编辑，默认填入平台默认目录；保存前校验目录可创建、可写；端口默认 `8080`，被占用时壳自动换空闲端口。
- 局域网选项默认勾选，但家庭初始化完成前只监听 `127.0.0.1`；壳通过 `/api/v1/bootstrap` 的 `needsSetup` 判断初始化状态，完成后自动重启并开放局域网。
- 配置损坏时首启页顶部展示错误与备份文件路径，用户重新填写并保存后生成新的 `desktop.json`。
- 已配置用户启动时同样先显示启动进度，后端就绪后壳导航到业务页面；启动失败时在页面内展示错误与日志路径。
- 所有提示使用页面内联错误块，不调用浏览器原生 `alert`/`confirm`。

### 5.4 托盘与菜单

托盘菜单项：

| 菜单项 | 行为 |
|---|---|
| 打开主界面 | 显示并聚焦主窗口 |
| 在浏览器打开 | 系统浏览器打开 `http://127.0.0.1:<port>/` |
| 打开数据目录 | 用系统文件管理器打开数据目录 |
| 允许局域网访问 | 切换 `lan`，保存后重启后端 |
| 开机自动启动 | 切换 `autostart`，调用系统自启接口 |
| 重启服务 | 停止旧后端并重新拉起 |
| 退出 | 停止后端并退出进程 |

- 托盘创建失败时（如 Linux 缺少 AppIndicator），壳记录 `<data_dir>/logs/desktop.log` 并标记托盘不可用；此时关闭主窗口直接退出应用并停止后端，不保留后台孤儿进程。
- macOS 额外安装应用菜单与编辑菜单（撤销/重做/剪切/复制/粘贴/全选），保证输入框快捷键正常；菜单栏也提供打开主界面、打开数据目录、重启服务与退出。点击 Dock 图标时通过 `RunEvent::Reopen` 恢复主窗口。
- 壳自身关键事件（配置读取失败、托盘不可用、自启失败、后端重启原因）同时写入 `<data_dir>/logs/desktop.log`。

### 5.5 导航与安全

- 主窗口只允许加载 Tauri 本地协议与当前后端端口（`127.0.0.1` / `localhost` / `::1` 且端口等于本次后端端口）。
- 其他 `http`/`https`/`mailto`/`tel` 导航与新窗口请求交给系统默认程序打开，WebView 不加载任意外部页面。
- 主窗口导航到本地服务后，不向远程页面开放 Tauri 命令：注入脚本不调用 `invoke`，`capabilities/default.json` 只服务本地首启页。
- 首版只提供 HTTP：本机回环与局域网 HTTP。后端目前不自签证书，且 macOS WKWebView 对自签证书处理复杂；需要 HTTPS 时继续用反向代理，或后续版本再补自签方案。
- 后端 CSP、同源校验、会话 Cookie 逻辑保持不变；WebView 与后端同源，不涉及跨域。

### 5.6 前端适配

桌面构建通过 `DESKTOP_BUILD=1` 关闭 `vite-plugin-pwa`，产物不包含 Service Worker 注册脚本；`desktop/src/desktop-init.js` 由壳在主窗口每次加载时注入，作为历史残留清理与快捷键补充：

- 注销已有 Service Worker 注册并清理 Cache Storage，避免旧版本残留缓存影响升级。
- 补充快捷键：`F5` / `Cmd/Ctrl+R` 刷新，`Alt+←` / `Alt+→` 后退/前进。
- 不覆盖 `navigator.serviceWorker.register`，不修改 `web/` 业务代码，不改变 API 基址与路由。

### 5.7 后端适配

后端改动仅两处：

1. `internal/httpapi/server.go` 的 `readVersion()` 优先读取 `MYMOMENTS_VERSION`，未设置时继续读 `/version.txt`，再回退默认版本，并补单测。
2. 新增 `internal/runlock`，服务启动时对数据目录加排他锁（Unix `flock` / Windows `LockFileEx`），锁冲突时输出明确日志并退出。

其余接口、数据库迁移、数据布局与 Docker 版完全一致。

### 5.8 打包与 sidecar 注入

- `desktop/src-tauri/tauri.conf.json` 通过 `bundle.externalBin: ["binaries/mymoments-backend"]` 声明 sidecar。
- 构建脚本 `desktop/scripts/build-backend.sh <target-triple>`：
  1. `cd web && npm ci && DESKTOP_BUILD=1 npm run build`；
  2. 将 `web/dist` 复制到 `internal/webui/static`；
  3. `CGO_ENABLED=0 GOOS/GOARCH go build` 输出到 `desktop/src-tauri/binaries/mymoments-backend-<target-triple>[.exe]`。
- CI 使用 `desktop/scripts/verify-backend.sh` 对安装包内的后端做存在性、可执行权限与 `/readyz` 冒烟验证。
- 目标三元组映射：

| 平台 | Rust target | GOOS / GOARCH | 安装包 |
|---|---|---|---|
| macOS arm64 | `aarch64-apple-darwin` | `darwin` / `arm64` | `.app` + `.dmg` |
| Windows x64 | `x86_64-pc-windows-msvc` | `windows` / `amd64` | NSIS `.exe` |
| Linux x64 | `x86_64-unknown-linux-gnu` | `linux` / `amd64` | `.deb` + `.AppImage` |

- 图标复用现有品牌资源 `docs/logo/mymoment.png` 派生的图标集，放在 `desktop/src-tauri/icons/`。
- Windows 安装包使用 `embedBootstrapper` 内嵌 WebView2 引导程序（缺少 WebView2 时联网安装）。
- 首版不做开发者证书签名与 Apple 公证，macOS 首次打开需右键「打开」。
- Linux 需要系统提供 `libwebkit2gtk-4.1`、`libgtk-3`、`libayatana-appindicator3`。

### 5.9 升级与卸载

- 升级只替换程序文件，数据目录与 `desktop.json` 保留；首版不内置自动更新与版本检查，用户下载新安装包覆盖安装，后续可按 mybooks 增加。
- 卸载只删除程序与桌面快捷方式，不删除数据目录；备份方式与 Docker 相同：复制数据目录即可。
- 数据库迁移仍由 Go 服务启动时自动前向执行。
- 同一数据目录同时只允许一个后端进程；桌面版与 Docker 共用目录前需先停止另一方。

## 6. 目录与文件结构

```text
desktop/
├─ .gitignore
├─ package.json
├─ package-lock.json
├─ scripts/
│  ├─ build-backend.sh              # 构建前端 + Go sidecar 到 binaries/
│  └─ verify-backend.sh             # CI 对打包后的后端做就绪冒烟
├─ src/
│  ├─ index.html                    # 首启向导
│  └─ desktop-init.js               # 注入脚本（禁用 SW、桌面快捷键）
└─ src-tauri/
   ├─ Cargo.toml
   ├─ Cargo.lock
   ├─ build.rs                      # 声明自定义命令权限
   ├─ tauri.conf.json               # 产品名/identifier/externalBin/打包配置
   ├─ capabilities/
   │  └─ default.json               # 本地首启页命令权限
   ├─ icons/                        # 应用图标
   └─ src/
      ├─ main.rs                    # 窗口、托盘、菜单、导航、命令、生命周期
      ├─ config.rs                  # desktop.json 与平台数据目录
      └─ backend.rs                 # sidecar 启动、端口选择、就绪探针、停止
```

## 7. GitHub Actions 构建流水线

流水线：`.github/workflows/build-desktop.yml`。

| 项 | 规则 |
|---|---|
| 触发 | `workflow_dispatch`（可填版本号与平台）或 `release: published` |
| 版本号 | 输入版本 → Release tag 去掉 `v` → tag ref 去掉 `v` → `0.0.0-dev.<run_number>` |
| 发布位置 | 手动触发默认发布到 `desktop-v<version>` 草稿 Release；Release 触发则上传到对应 Release |
| 平台矩阵 | `windows-latest`（x64）、`macos-latest`（arm64）、`ubuntu-22.04`（x64） |

构建步骤（各平台一致）：

1. 检出代码，安装 Node 22、Go 1.23、Rust stable 与目标 target。
2. Linux 安装 `libgtk-3-dev`、`libwebkit2gtk-4.1-dev`、`libayatana-appindicator3-dev`、`librsvg2-dev`、`patchelf` 等依赖。
3. `desktop/` 下 `npm ci`。
4. 运行 `desktop/scripts/build-backend.sh <target>` 生成内嵌前端的 Go sidecar。
5. 同步版本号到 `desktop/src-tauri/tauri.conf.json` 与 `Cargo.toml`（仅构建工作区修改，不提交回仓库）。
6. `tauri build --target <target> --bundles <bundles>`。
7. 运行 `desktop/scripts/verify-backend.sh` 校验安装包内后端存在、可执行且 `/readyz` 正常；Linux 额外用 `dpkg-deb -c` 检查 `.deb` 包含 `mymoments-backend`。
8. 重命名并上传到 Release：

| 平台 | 产物名 |
|---|---|
| Windows | `mymoments_<version>_windows_x64_setup.exe` |
| macOS | `mymoments_<version>_macos_arm64.dmg` |
| Linux | `mymoments_<version>_linux_amd64.deb`、`mymoments_<version>_linux_amd64.AppImage` |

本地构建：

```bash
cd desktop
npm ci
bash scripts/build-backend.sh aarch64-apple-darwin   # 按当前平台替换 target
npm run tauri -- build --target aarch64-apple-darwin --bundles dmg
```

## 8. 实施步骤与状态

| 步骤 | 内容 | 状态 |
|---|---|---|
| 1 | `desktop/src-tauri` 工程、配置读写、sidecar 启动与健康检查 | 已完成（含首启局域网门控、配置损坏备份、托盘不可用退出兜底） |
| 2 | 首启向导、托盘菜单、单实例、开机自启、关闭到托盘 | 已完成（含 macOS Dock 恢复、桌面壳日志） |
| 3 | 注入脚本与前端适配 | 已完成（桌面构建关闭 PWA，注入脚本仅清理残留与快捷键） |
| 4 | 后端 `MYMOMENTS_VERSION` 与数据目录互斥锁 | 已完成（含单测） |
| 5 | GitHub Actions 三端构建、产物内后端冒烟与上传 | 已完成（脚手架） |
| 6 | 本地真机联调与安装包验证 | 待执行 |

## 9. 验收标准

- [ ] macOS arm64 `.dmg` 安装后双击可启动，首启向导完成设置后进入业务页面，关闭窗口收进托盘，托盘退出后进程结束；点击 Dock 图标可恢复主窗口。
- [ ] Windows x64 安装包在缺少 WebView2 的机器上可引导安装，安装后启动流程与 macOS 一致。
- [ ] Linux `.deb` / `.AppImage` 可安装运行，托盘菜单可用；托盘不可用时关闭主窗口直接退出并停止后端，无残留进程。
- [ ] 首次启动且家庭未初始化时仅 `127.0.0.1` 可访问；完成家庭初始化后自动切换到 `0.0.0.0`（局域网开启时），托盘关闭局域网后仅本机可访问。
- [ ] 后端被手动结束后，壳在约 10 秒内自动重启并恢复页面访问。
- [ ] `desktop.json` 损坏时原文件备份为 `desktop.json.corrupt.<时间戳>`，首启页提示备份路径，不静默覆盖。
- [ ] 同一数据目录启动第二个后端进程会失败并输出 `data-lock` 日志。
- [ ] 桌面构建产物不注册 Service Worker，历史缓存被清理。
- [ ] 将 Docker `/data` 内容复制到桌面数据目录后，账号、账目、健康数据、媒体均可正常读取。
- [ ] 升级/卸载后数据目录仍保留。
- [ ] `build-desktop.yml` 一次运行产出三端安装包，安装包内后端通过 `/readyz` 冒烟验证并上传到 Release。

## 10. 风险与开放问题

| 风险 / 问题 | 影响 | 处置建议 |
|---|---|---|
| macOS 未公证 | 首次打开被 Gatekeeper 拦截 | 文档说明右键「打开」；后续按需接入签名与公证 |
| 首启家庭未初始化 | 同网段设备抢先调用初始化接口 | 初始化完成前仅监听 `127.0.0.1`，完成后按局域网开关自动切换 |
| 局域网 HTTP 明文 | 同网段可嗅探 | 家庭初始化完成后默认开放局域网，托盘可关闭；HTTPS 走反向代理或后续迭代 |
| 端口被占用 | 配置端口不可用 | 壳自动回退空闲端口；页面/托盘按实际端口访问 |
| 托盘不可用 | Linux 无 AppIndicator 时无法常驻托盘 | 托盘创建失败时关闭窗口直接退出并写 `desktop.log`；文档说明 |
| 配置损坏 | 首启配置无法解析 | 自动备份为 `desktop.json.corrupt.<时间戳>` 并在首启页提示，不静默覆盖 |
| 多进程共用数据目录 | 并发写 SQLite | 后端持有 `.moments.lock` 排他锁，第二个进程启动失败并记录 `data-lock` 日志 |
| 自动更新未内置 | 用户需手动下载覆盖安装 | 首版接受，后续按 mybooks 增加版本检查与下载 |
| Linux 发行版 WebKit 版本差异 | 部分老系统无法启动 | 文档注明依赖；优先支持 Ubuntu 22.04+ 与主流滚动发行版 |
| 自签证书 | WebView 拒绝加载 | 首版不提供 HTTPS；不做自签 |
| 数据目录被用户改到无权限路径 | 后端启动失败 | `save_setup` 时创建并校验目录可写，失败返回明确错误 |
| Windows 杀进程非优雅 | SQLite WAL 未 checkpoint | SQLite 崩溃安全，启动自动恢复；如需更优雅可后续加控制端点 |

## 11. 待评审确认

1. 产品名与 identifier 使用 `MyMoments` / `cn.mymoments.desktop`，与现有 `apps/` 的 `cn.mymoments.app` 区分。
2. 首版是否只做 HTTP，不提供桌面内置 HTTPS。
3. 关闭窗口默认收进托盘（与 mybooks 一致），是否需要提供「关闭即退出」选项；托盘不可用时已固定为关闭即退出。
4. 是否需要在首启向导提供「选择已有数据目录」按钮（当前为可编辑路径输入框）。
5. 首版不内置自动更新，是否接受后续再补版本检查。
