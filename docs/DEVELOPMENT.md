# 开发文档

面向贡献者的构建、测试与实现细节。普通用户使用说明见 [README](../README.md)，协议与实现细节见 [协议与实现笔记](PROTOCOL.md)。

## 目录结构

```
main.go              参数、登录、会话保存、多账号、启动窗口、加密初始化
Makefile             固化 -tags goolm 的构建/测试命令与 make cross 交叉编译
.github/workflows/build.yml 三平台原生构建 + 测试 + 交叉编译矩阵
matrix/
  client.go          Matrix Client-Server API 的一个小子集
  api.go             历史、房间管理、account_data、push rules、目录、presence 等端点
  api_extra.go       邀请处理、封禁/举报、事件与关系查询（稳定化 /relations）、资料/状态写入
  api_pushrules.go   推送规则读取、启停、关键词高亮规则与完整 upsert
  api_threads.go     MSC4306 话题订阅/通知偏好与 thread_id 已读回执
  api_search.go      POST /search 的 room_events 分类、room 范围与分页
  api_rooms.go       权限等级、加入规则、可见性、别名、目录、空间、升级、knock
  formatted.go       composer Markdown → org.matrix.custom.html 的安全转换
  relations.go       回复/编辑/表情/线程的 content 构造与加密事件通道
  actions_threads.go 话题读取、合并、m.thread 回复、订阅与话题已读回执
  actions_pushrules.go 推送规则 Session facade
  actions.go         Session 动作：回溯、房间、标记、typing、登出
  actions_extra.go   Session 动作：邀请、用户目录、置顶、编辑历史、上下文跳转等
  actions_rooms.go   Session 动作：权限校验、房间设置读写、别名/空间/升级
  accounts.go        多账号账本与会话文件命名
  media.go           mxc 解析、媒体上传/下载、认证媒体端点回退
  attachment.go      附件发送、附件下载与解密
  crypto.go          Olm/Megolm 状态机、事件加解密、房间状态
  actions_verification.go 发起/接受/确认/取消 SAS 的 Session facade
  verification.go    mautrix verificationhelper 适配与 SAS/emoji 阶段管理
  crypto_extra.go    交叉签名、SSSS 恢复密钥、密钥备份恢复、密钥请求
  crypto_backup.go   密钥备份写入端与设备自签名验证
  cryptostore.go     加密状态的 pickle 持久化（纯文件，0600）
  persist.go         本地消息历史落盘（原子写，0600；可选 AES-GCM 加密）
  search_index.go    本地全文索引（倒排表 + 版本号失效重建）
  model.go           协议无关的数据结构（Room / Message / Attachment / State）
  store.go           线程安全状态、/sync 折叠、乐观发送、未读、解密钩子
  store_extra.go     富事件折叠、历史合并、搜索、话题行、恢复、持久化节流
  session.go         /sync 长轮询、退避重试、发送与已读
  demo.go            离线示例数据（走同一条 ApplySync 路径）
panel/
  view.go            widget 树、布局、选择与滚动状态、快捷键
  login.go           GUI 登录表单与设置生效
  settings.go        设置模型、明文/密文加载与 0600 原子持久化
  settings_crypto.go 设置文件 AES-GCM envelope 与本地密钥管理
  settings_ui.go     设置面板开关与通知规则入口
  surface.go         自定义绘制：圆角、气泡、头像、文字换行
  overlay.go         统一浮层框架（菜单/搜索/房间/账号/加密/预览/多行编辑）
  overlay_actions.go 浮层动作与房间、消息操作
  thread_ui.go       话题浮层、分页、回复发送、未读 badge 与订阅偏好
  verification_ui.go SAS/emoji 验证浮层
  pushrules_ui.go    服务端通知规则列表与启停/删除
  pushrules_editor.go 完整 condition / actions 编辑器与 upsert
  edit_diff.go       编辑历史词级 diff
  space_batch_ui.go  空间层级批量管理与目录筛选解析
  space_graph_ui.go  拖拽式空间层级编辑器（自绘区域与鼠标手势）
  directory_ui.go    公开目录筛选面板与过滤查询
  search_ui.go       本地 / 服务端搜索双模式、范围切换与分页
  upload_ui.go       上传进度/取消、剪贴板路径发送
  dragdrop.go        窗口拖放路径归一化与串行发送队列
  drop_darwin.go     AppKit NSDraggingDestination 桥接（purego，无 CGO）
  drop_other.go      非 macOS 的降级入口
  playback_ui.go     音视频下载到临时文件与系统播放器入口
  player_ui.go        应用内播放器（播放/暂停/停止、进度、WAV 波形）
  player_process_*.go 平台播放进程与 SIGSTOP/SIGCONT 控制
  richstyle.go       formatted_body 样式解析、样式化换行与配色
  tools_extra.go     分页结果浮层、邀请/成员/资料/置顶/目录等动作
  room_settings.go   房间设置面板与治理动作分发
  room_settings_lists.go 别名/标签/封禁/层级/版本/状态事件子浮层
  links.go           纯文本 URL 识别、命中检测与系统浏览器打开
  accounts_ui.go     账号切换 UI
  crypto_ui.go       设备与密钥工具 UI
  notify.go          新消息桌面通知
  history_ui.go      滚动到顶时翻页与视口补偿
  richtext.go        HTML 压平、mxc 头像纹理
  media_ui.go        附件卡片、纹理缓存、气泡命中、下载保存
  picker_ui.go       文件选择器浮层
  files.go           只读目录源、下载路径防覆盖
  roomlist.go        左栏会话列表
  conversation.go    中间气泡流
  detail.go          右栏详情、动作与工具入口
  theme.go           Telegram Night/浅色配色、原生控件主题与时间格式化
  rail.go            左侧图标导航栏与主菜单抽屉
  composer.go        输入框底栏、回形针/表情/麦克风/发送图标
  info_panel.go      居中会话资料卡（动作块、共享内容、成员列表）
  settings_panel.go  Telegram 风格设置面板（账号卡、图标行、缩放滑块）
  visual_test.go     离屏真实渲染 + 截图
  interaction_test.go 滚动、按钮命中区域等交互回归
```

默认主题是 Telegram Night（`DefaultSettings().Theme = "dark"`），`panel/theme.go` 同时给自绘 surface 和 `widget.Config`（`BgColor` / `BorderRadius` / `BorderWidth` / `MaskColor`）供色，切换夜间模式时两套一起换。`computeFrame` 的 `leftW` 是「图标栏 + 会话列表」的右边界，`railW` 固定 64；图标栏画在 sidebar surface 内，所以聊天区与右栏的坐标不需要跟着偏移。

界面不是在 GoUI 里加控件，而是用它的 `widget.Base` / `render.CommandBuffer` / `TextRenderer` 写了自定义 surface，再用 `SetLayout` 精确摆放。浮层沿用同一模式：自定义 surface 画框架和列表，库控件（`Input` / `TextArea` / `FilePicker` / `Button`）只负责输入与焦点。这样气泡、圆角头像、未读胶囊这些 Telegram 特有的材质能用库本身的字体度量、裁剪和 z-order，不会和内置控件打架。

字体管线默认用灰度覆盖率图集；加 `-sdf` 时字体引擎改生成 SDF 距离场，图集在写入纹理前解码回覆盖率，所以 Metal / Vulkan / GL / DX / Godot 共用同一套文字着色器，不需要为每个后端准备第二套 shader。两种格式必须一致配置，不一致时启动会直接报错而不是画出糊字。


## 开发常用命令

```bash
make fmt                      # gofmt -tags goolm ./...
make vet                     # 关闭 unsafeptr 分析器：AppKit 桥接要把 purego 返回的 C 地址转回指针读 C 字符串
make test                     # 协议 + 状态 + 视觉分组跑，避免 AppKit 主线程限制
make race                     # 并发检查
make test-visual              # 逐个视觉用例独立进程跑并重新生成截图
make build
make cross                    # 一次编出 5 个平台/架构产物到 dist/（见下节）
```

视觉测试会用真实的离屏窗口、渲染后端和字体引擎跑一帧，截图存在 `panel/testdata/screenshots/`：

- `telegram_layout.png` — 1280×800 三栏完整布局
- `telegram_narrow.png` — 900×640，右栏自动收起
- `telegram_sdf.png` — 1280×800，开启 SDF 字形图集后的同一布局
- `telegram_picker.png` — 1280×800，附件选择器浮层（用固定 fixture 目录）
- `telegram_menu.png` — 1280×800，图标栏汉堡按钮展开的主菜单抽屉
- `telegram_info.png` — 1280×800，标题栏打开的会话资料卡
- `telegram_settings.png` — 1280×800，Telegram 风格设置面板
- `telegram_light.png` — 1280×800，切回浅色配色后的同一布局
- `telegram_avatar_image.png` — 1280×800，真实 mxc 头像纹理 + 已发送图片消息（`TestVisualMxcAvatarAndSentImage`）
- `telegram_image_viewer.png` — 1280×800，点击图片消息后的大图预览
- `telegram_rounded_blur.png` — 400×300，`TestVisualRoundedBackdropBlur` 用真实 Metal 后端验证圆角背景模糊的 SDF 遮罩（圆外保持原背景、圆内被 scrim 压暗）

真实头像与图片消息用 `panel/avatar_image_test.go` 覆盖：构造带 `m.room.avatar` 与 `m.image` 事件的 sync fixture，把 PNG 字节预置进 `thumbBytes`，走完整的 `image.Decode → CreateTexture → UpdateTexture → DrawImage`；断言头像中心像素是图片本身、圆外是面板背景、缩略图与大图纹理都成功创建，并断言列表行间不再出现分隔线。注意 `render.ImageCmd` 必须显式带 `Tint: uimath.ColorWhite`：Metal 后端把纹理 alpha 直接乘以 `Tint.A`，零值会让图片完全透明（GL 后端会自动补白色，所以这个问题只在 Metal 上暴露），`TestImageCommandsAlwaysSetTint` 用 AST 守卫所有 `ImageCmd` 字面量。圆形头像与内嵌图片直接传 `ImageCmd.Corners`（ui v0.4.8 起 Metal / GL 与其余后端一致地做 GPU 圆角遮罩），不再在客户端对纹理做逐像素 alpha 遮罩。

视觉层依赖 `github.com/kasuganosora/ui v0.4.12` 的三个能力：真实矢量路径
（`CmdTriangles` / `DrawPath`，用于线性图标、气泡尾巴与已读双勾）、全后端
圆角图片遮罩（`ImageCmd.Corners`，用于圆形头像与内嵌图片）、以及浮层背景
模糊（`DrawBlur`，v0.4.9 起 `BlurCmd.Corners` 支持圆角裁切，v0.4.10 起 `ClampedCorners()` 统一各 fallback 的半径上限，v0.4.11 起 Metal / GL / Vulkan / DX9 / DX11 的 `roundedRectSDF`、AA 带与 1px 抗锯齿 pad 完全对齐，v0.4.12 起 Godot 嵌入宿主的 `SoftwareBackend` 也用同样的 SDF / AA / 圆角背景模糊）。本地 `go.work` 指向 `../ui`，CI 与 `make cross` 用
`GOWORK=off` 解析已发布的 tag；改动 ui 库后要先发版并升级 `go.mod`，否则
交叉编译会找不到新增 API。

测试还会检查三个栏都不是空白、`computeFrame` 在各尺寸下不产生负宽度、气泡底部锚定正确、滚轮方向和按钮命中区域正确。登录 / 设置 / 验证 / 话题 / 推送规则 / 空间批量管理 / 目录筛选 / 拖拽式层级编辑器 / 双模式搜索这些浮层用纯状态测试覆盖 rows、分页、按钮命中区域、输入控件跟随字段、拖拽手势落点、关闭时输入复位和动作分发，不额外生成截图。协议层用 `httptest` 锁住 wire shape（`/search` 的 `filter.rooms`、`/publicRooms` 的 `room_types`、`/pushrules` upsert、话题订阅与已读回执），异步 UI 回调统一断言「先 `postUI`、再由 `Layout` 消费」；`panel/ui_thread_test.go` 还做源码级守卫，解析每个 `go func` 字面量、禁止在 `postUI` 闭包之外直接读写 widget tree 或 UI 状态（worker 侧统一走 `toastAsync` / `openListAsync` / `setOverlayRowsAsync` / `markDirtyAsync`）；浮层结果还带 `ovSeq` 代次号，请求在浮层被关闭或替换后才返回时直接丢弃，不会把旧面板重新弹出；设置文件加密用临时目录验证密文形状、nonce 不复用、缺密钥/改密文的明确报错与明文回退。

视觉测试把演示数据的时钟和相对时间标签的时钟都固定到同一个时刻（`LoadDemoAt` + `labelNow`），所以连续跑两次得到的 PNG 是逐字节一致的；否则消息时间戳跟着 `time.Now()` 漂移，每次跑测试都会把 golden 改成一份新噪声。

需要离屏窗口的测试统一以 `TestVisual` 开头，`make test` / `make race` 会调用 `make test-visual`，把每个用例放进独立进程跑（AppKit 要求 `NSWindow` 在主线程实例化，同一进程里连续创建多个离屏窗口偶发原生崩溃）。CI 的 macOS job 也调用同一个 target。纯状态与命中区域测试用 `headlessEnv`：同一棵 widget tree、同一套 Layout，但不创建原生窗口和字体后端，所以 `-race` 下不会再撞上 AppKit 断言。

macOS AppKit 偶发报「NSWindow 只能在主线程实例化」，这是测试窗口在非主线程创建时的平台限制，`-race` 下更容易触发。`make race` 因此分三步：`matrix` 包全程 `-race`、`panel` 的非视觉测试 `-race`、视觉测试不加 `-race`；纯状态测试不创建窗口，不会触发该问题。视觉测试偶发崩溃时重跑一次即可。

## 跨平台构建与 CI

`.github/workflows/build.yml` 在推到 `main`、PR 和手动触发（`workflow_dispatch`）时跑两个 job：

| Job | 做什么 |
| --- | --- |
| `native` | macOS / Linux / Windows 各自在原生 runner 上 `go build -tags goolm ./...`、`go vet -unsafeptr=false`、`go test`（协议 / 状态 / 主包，以及 `panel` 的非视觉用例），再构建带 `-trimpath -ldflags '-s -w'` 的发布二进制，用 `-list-accounts` 做一次不开窗口的冒烟，最后上传 artifact |
| `cross` | 在 Linux 上交叉编译 5 个 `GOOS/GOARCH` 组合，覆盖原生 runner 之外的架构；只编译不运行 |

构建全程 `CGO_ENABLED=0` + `GOWORK=off`：不需要 libolm、C 编译器或本地 `go.work`，等价于独立 clone（`go.work` 本来就被 `.gitignore` 忽略）。`-tags goolm` 让 mautrix 用纯 Go Olm；GoUI 的平台渲染 / 字体库是运行时通过 purego / syscall 动态加载的，所以编译期不需要平台 SDK。Windows job 用 Git Bash 跑命令，三个平台共用同一套脚本。

| 平台 | 支持架构 | 交叉编译产物 |
| --- | --- | --- |
| macOS | amd64 / arm64 | `matrix-client-darwin-amd64` / `matrix-client-darwin-arm64` |
| Linux | amd64 / arm64 | `matrix-client-linux-amd64` / `matrix-client-linux-arm64` |
| Windows | amd64 | `matrix-client-windows-amd64.exe`（同包附 `libfreetype.dll`） |

原生 runner 的 artifact 名不带架构后缀：`matrix-client-darwin` / `matrix-client-linux` / `matrix-client-windows`。每次构建在 Actions 页面的 Artifacts 里下载即可。

`make cross` 一条命令就能把上表 5 个产物全编到 `dist/`（目录被 `.gitignore` 忽略），并把 Windows 需要的 `libfreetype.dll` 一起复制过去；矩阵与 CI 的 `cross` job 保持一致。单条手动交叉编译（不需要对应平台的机器）：

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags goolm -o matrix-client.exe .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -tags goolm -o matrix-client .
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -tags goolm -o matrix-client .
```

运行期系统依赖：Linux 需要 `libfreetype.so.6`（Debian/Ubuntu 装 `libfreetype6`，Fedora 装 `freetype`）与可用的 OpenGL / X11 环境；Windows 要让 `libfreetype.dll` 和 exe 同目录（CI 产物已打包，手动构建可从 GoUI 模块的 `font/freetype/libfreetype.dll` 复制）；macOS 用系统字体与 Metal / GL 后端，无需额外安装。`-backend auto` 会挑当前平台可用的后端。

CI 里 `make test-visual` 只在 macOS 跑（要创建真实离屏窗口并比对截图），其它平台的 `panel` 非视觉用例靠 `headlessEnv` 全跑；`TestReal*` 真机用例默认 Skip，不进 CI。文件权限断言（`0600`）只在 POSIX 平台生效：Windows 的 Go `FileMode` 来自只读属性，只能给出 `0666` / `0444`，无法表达 owner-only 位；测试用 `panel/test_platform_test.go` 的 `requireOwnerOnlyPerm` / `isolateUserDirs` 统一处理平台差异。


## 用真实 homeserver 联调

`matrix/real_formatted_test.go` 的 `TestRealFormattedBody` 跑 composer Markdown 的真实链路（发送 → 服务端 GET `/event` 验 `format` / `formatted_body` → `/sync` 回声回填 → 回复 / 编辑 / 话题回复 / 关闭格式）。`matrix/integration_test.go` 跑基础链路；`matrix/real_features_test.go` 跑加密房间 + 媒体的完整链路（创建加密房间 → 两设备密钥交换 → 加密文本 → 线上确认为密文 → 加密附件 → 明文附件 → 重启密钥后仍能解密），以及 `TestRealCrossSigning`（UIA 交叉签名 → 恢复密钥导入 → 密钥种子导出导入 → 设备信任列表）；`matrix/real_second_wave_test.go` 跑邀请/举报/置顶/资料/presence/上下文跳转/编辑历史等协议端点；`matrix/real_key_backup_test.go` 跑密钥备份写入端与幂等性；`matrix/real_rooms_test.go` 的 `TestRealRoomGovernance` 跑群治理链路（公开房间 → 目录可见性 → 完整 state / 权限等级 → join rules / history visibility / guest access → 别名生命周期 → 权限判定与升降级 → 封禁列表 → 设置加载 → 房间版本 / 空间层级）。

后续补齐的真机回归是 `matrix/real_threads_test.go` 的 `TestRealThreads`（话题根事件、内层 `m.in_reply_to`、`is_falling_back` 与稳定化 `/relations`）、`matrix/real_pushrules_test.go` 的 `TestRealPushRules`（关键词规则创建 / 停用 / 删除）、`matrix/real_restricted_test.go` 的 `TestRealRestrictedJoinRule`（space → 受限房间 → `allowed` → hierarchy → 回退 invite）、`matrix/real_verification_test.go` 的 `TestRealSASVerification`（同账号双设备自验证）和 `main_login_test.go` 的 `TestRealGUILogin`（flows 探测、密码登录与 whoami）；`matrix/real_directory_test.go` 的 `TestRealDirectoryFilter` 验证 `room_types` / 关键词组合与普通房间、空间的 `room_type` 字段（服务端不允许发布房间时自动跳过），`matrix/real_search_test.go` 的 `TestRealServerSearch` 验证 `/search` 命中、`filter.rooms` 范围与空结果。`matrix/real_thread_prefs_test.go` 的 `TestRealThreadNotifications` 跑双用户话题链路（MSC3773 未读数 → store badge → 快照派生 → `thread_id` 已读回执 → MSC4306 订阅 GET/PUT/DELETE）；服务端开启 MSC4306 时会先订阅再验通知计数，没开启时按可选能力跳过订阅部分。默认全部跳过，指向可丢弃的测试服务器即可：

```bash
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN=<token> \
go test -tags goolm ./matrix -run TestRealHomeserver -v

# 用一对 token，或一对 用户名/密码；state 目录按 device_id 分，可复用，
# 避免同一设备重复生成 Olm 账户导致服务端一次性密钥对不上
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_TOKEN_B=<token-b> \
MATRIX_TEST_STATE_DIR=/tmp/matrix-e2ee-state \
go test -tags goolm ./matrix -run 'TestRealMediaAndE2EE|TestRealCrossSigning' -v

# 交叉签名/密钥备份写入端需要 A 的密码做 UIA，并复用同一 state 目录
MATRIX_TEST_PASSWORD_A=<password-a> \
go test -tags goolm ./matrix -run 'TestRealSecondWave|TestRealKeyBackupWrite' -v

# 群治理 / 目录筛选回归只需要一个 token
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN=<token> \
go test -tags goolm ./matrix -run 'TestRealRoomGovernance|TestRealDirectoryFilter|TestRealServerSearch' -v

# 话题 / 推送规则 / 受限加入 / GUI 登录也只需要一个 token
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN=<token> \
go test -tags goolm ./matrix . -run 'TestRealThreads|TestRealPushRules|TestRealRestrictedJoinRule|TestRealFormattedBody|TestRealGUILogin' -v

# 话题未读数 / 话题级已读回执 / MSC4306 订阅偏好需要一对 token
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_TOKEN_B=<token-b> \
go test -tags goolm ./matrix -run TestRealThreadNotifications -v

# 交互式 SAS 自验证用 A 的密码与可复用的 state 目录
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_PASSWORD_A=<password-a> \
MATRIX_TEST_STATE_DIR=/tmp/matrix-e2ee-state \
go test -tags goolm ./matrix -run TestRealSASVerification -v

# 全套真机回归（把上面所有环境变量一起给齐）
go test -tags goolm ./matrix . -run '^TestReal' -count=1 -timeout 20m
```

基础链路也可以设 `MATRIX_TEST_TOKEN` 复用已有设备直登，避免共享测试服务器反复 `/login` 触发限流；登录本身会按 `retry_after_ms` 重试。测试里的建房间/加入会按 `retry_after_ms` 重试，但同一对设备短时间内反复跑仍会耗尽 Synapse 的房间创建配额，这种情况下换一对新设备或可丢弃的服务器即可。state 目录按 `device_id` 分，同一设备反复跑必须复用同一目录；如果删了它而服务端仍登记该设备的旧密钥，启动时会直接报一次性密钥冲突，这是状态损坏的明确信号，换新设备重跑即可。

全套 `TestReal*` 连跑会连续写 state、资料和 presence，客户端的幂等 PUT 会按 `retry_after_ms` 自动重试，所以 `-run '^TestReal'` 也能整体通过。`TestRealRoomGovernance` 在 Synapse 默认配置下会记一条「服务端不允许发布到目录」，这不是客户端失败：要测发布端点需给该服务器配置 `room_list_publication_rules`。空间层级端点走 `/_matrix/client/v1/.../hierarchy`，用 Synapse 源码里的 `PATTERNS` 核对过稳定化后的路径。同一设备反复跑会把服务端的一次性密钥堆到 500 把上限，`TestRealKeyBackupWrite` 因此用 `ShareKeys(ctx, -1)` 先向服务端查真实计数，让 mautrix 自行进入修复流程，而不是假设计数为 0 再传 50 把触发 `M_TOO_LARGE`。
