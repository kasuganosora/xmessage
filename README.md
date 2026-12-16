# Matrix Client

一个用 [GoUI](https://github.com/kasuganosora/ui) 写的桌面 Matrix 客户端，界面仿照 Telegram 的三栏布局。

- 左边：搜索框 + 会话列表（头像、置顶、未读、免打扰、最后一条消息）
- 中间：消息气泡流（日期分隔、发送者、时间、已发送标记、附件卡片、引用、编辑/置顶/已读标记、撤回原因、表情回应、富文本与可点击链接）+ 输入框
- 右边：会话详情（成员、主题、类型、加密、房间治理、置顶/通知开关、标记已读、邀请接受/拒绝）+ 四个工具入口

协议和界面是分开的：`matrix/` 只管网络和状态，`panel/` 只管画界面，根目录 `main.go` 只负责参数和窗口。

## 先跑起来

需要 Go 1.26+。GoUI 通过 Go 模块拉取（`github.com/kasuganosora/ui v0.4.7`），不用自己准备源码。

端到端加密用纯 Go 的 goolm 实现（mautrix-go 的 `crypto/goolm`），**所有 go 命令都要带 `-tags goolm`**：不带这个 tag，mautrix 会默认去链接 C 库 libolm。项目里有 `Makefile` 固化了这些参数：

```bash
git clone git@github.com:kasuganosora/xmessage.git
cd xmessage
make run                  # 等价于 go run -tags goolm .
go run -tags goolm .      # 没有任何凭据时自动进入演示模式
```

v0.4.7 起 GoUI 才有 `AppOptions.FontSDF` 和 Metal 文字覆盖率修复；更早版本会把覆盖率当成 SDF 阈值化，字会发虚、笔画缺角。

如果要同时改 GoUI 和本客户端，可在本地自建 `go.work` 指向同级的 `../ui`（该文件被 `.gitignore` 忽略，不会进仓库，也不会影响独立 clone）：

```
go 1.25.0

use (
	.
	../ui
)
```

演示模式不需要服务器，内置 6 段示例会话；输入框可以直接发消息，会有一条自动回复。

想连真实的 homeserver：

```bash
# 用密码登录（只用来换 token，密码不落盘；本次进程内可用于交叉签名的 UIA）
go run -tags goolm . -homeserver https://example.org -user @me:example.org -password '你的密码'

# 或者直接用 access token
go run -tags goolm . -homeserver https://example.org -token '你的 token'
```

只支持 SSO 的服务器会给出明确提示：浏览器完成认证后把 access token 传给 `-token` 即可。

登录成功后，token 和设备 ID 会存到系统配置目录下的 `matrix-client/session.json`（权限 `0600`），下次直接 `make run` 就能接着用。加密密钥另存在 `matrix-client/crypto/<设备标识>.json` 和同名 `.key`（都是 `0600`）：Olm 会话用 pickle key 加密后落盘，重启不会丢历史消息的解密能力。消息本身另存 `matrix-client/history/<账号设备哈希>.json`（同样是 `0600`，每房间最多 500 条），重启后先恢复本地记录再续 `/sync`。

要退出登录（会调用服务端 `/logout` 撤销令牌，并删除本地会话与历史）：

```bash
go run -tags goolm . -logout
```

常用参数：

| 参数 | 说明 |
| --- | --- |
| `-demo` | 强制离线演示模式 |
| `-homeserver` | homeserver 地址，没写 `https://` 会自动补 |
| `-user` / `-password` | 密码登录用；密码不落盘 |
| `-token` | 直接用 access token，优先于密码 |
| `-session` | 自定义会话文件路径 |
| `-logout` | 撤销服务端令牌并删除本地会话与历史后退出 |
| `-account` | 使用已保存的某个账号（`user_id\|device_id`） |
| `-list-accounts` | 列出已保存的账号后退出 |
| `-backend` | 渲染后端：`auto`（默认）/ `metal` / `vulkan` / `gl` |
| `-sdf` | 字形走 SDF 距离场图集（默认灰度覆盖率图集） |
| `-width` / `-height` | 窗口大小，默认 1280×800 |
| `-no-e2ee` | 关闭端到端加密（加密房间会显示「无法解密」，排查用） |

## 界面能做什么

- 左侧搜索框实时过滤会话；滚轮滚动列表；点击切换会话（顺带清未读）
- 中间输入框回车或点「发送」发消息：先显示乐观回显，服务器确认后替换成真实事件，失败会标红；输入时会发 typing 通知
- `⇱` 展开多行编辑器（Enter 换行、点「发送」提交），`＋` 打开文件选择器（只读目录浏览），选中后上传并发送；演示模式不发送附件
- 附件气泡显示文件名、大小和图片缩略图；点击图片附件打开大图预览，非图片附件或预览里的「保存」把原文件（或解密后的原文件）存到 `~/Downloads`，同名自动加序号
- **右键消息**打开菜单：回复、编辑、撤回、👍 回应、复制文本、打开/保存附件、置顶/取消置顶、查看编辑历史、载入附近消息、举报消息；撤回与编辑会在服务端成功后立即更新本地行
- 气泡渲染 `m.in_reply_to` 引用块、「已编辑」「置顶」「已读 N」标记、撤回原因、`m.annotation` 表情胶囊；`org.matrix.custom.html` 会被压平成纯文本（保留换行、去掉标签、解码实体），文本里的 `http(s)://` 链接会高亮且可直接点开系统浏览器
- 滚到最旧一条时自动用 `/messages` 向前翻页，视口位置保持不变；`/sync` 的 `limited` 时间线会用 `prev_batch` 补齐 gap；`/context` 跳转会把目标事件居中
- 右栏可以置顶会话、开关消息通知、标记已读（置顶写 `m.tag`，免打扰写 push rules，都会同步到服务端且失败回滚）；收到邀请时右栏直接给出「接受邀请 / 拒绝邀请」；底部四个按钮打开**搜索消息 / 房间与成员 / 账号 / 端到端加密**
- 房间工具支持创建房间、创建加密房间、创建公开群、创建空间、发起私聊（同时写 `m.direct`）、加入房间/别名、申请加入（knock）、浏览公开房间目录（按 `next_batch` 翻页）、邀请成员、查看精确成员列表（点成员看资料、发起私聊、移出或封禁、设置权限）、用户目录搜索、待处理邀请、置顶消息列表、改房间名/主题、开启房间加密、离开房间
- **房间设置面板**：权限与管理员（成员等级 0/50/100、任意成员升降级、ban/kick/invite/redact/state_default/events_default/users_default 门槛）、加入方式、历史可见范围、访客访问、公开目录发布、别名与空间层级（发布/删除/解析别名、主别名、添加父子关系）、房间头像（mxc 地址）、房间标签、封禁列表、房间升级、忘记房间、完整状态事件、空间层级浏览与前往升级后的房间
- 权限判定在客户端先做一遍：右栏显示「我的权限 + 加入方式」，设置行标注「可修改 / 需要更高权限」，权限不足直接提示而不是发一个注定 `M_FORBIDDEN` 的请求
- 通用结果浮层每页 6 行，带上一页/下一页按钮和页码，长成员列表/目录不会只显示前几行
- 加密工具列出本账号设备与信任状态，可生成交叉签名、导出/导入恢复密钥、导出/导入密钥种子、启用并上传密钥备份、验证本账号设备（自签名）、从线上密钥备份恢复历史会话密钥
- 账号工具列出已保存账号并切换（切换会带 `-account` 重启进程，每个账号有独立会话、历史和加密状态），也可登出当前账号
- 快捷键：`Ctrl+F` 搜索、`Ctrl+K` 房间工具、`Esc` 关闭浮层；点浮层外的遮罩也能关闭
- 新消息会发桌面通知（macOS 用 `osascript`，其它平台降级为应用内 toast）；私聊标题懒加载对方 presence
- 中间右上角 `⋯` 可以收起/展开右栏；窗口窄于 1040 时右栏自动收起
- 底部状态栏显示连接状态（演示 / 已连接 / 连接中断 / 连接中）

## 目录结构

```
main.go              参数、登录、会话保存、多账号、启动窗口、加密初始化
Makefile             固化 -tags goolm 的构建/测试命令
matrix/
  client.go          Matrix Client-Server API 的一个小子集
  api.go             历史、房间管理、account_data、push rules、目录、presence 等端点
  api_extra.go       邀请处理、封禁/举报、事件与关系查询、资料/状态/房间 state 写入
  api_rooms.go       权限等级、加入规则、可见性、别名、目录、空间、升级、knock
  relations.go       回复/编辑/表情的 content 构造与加密事件通道
  actions.go         Session 动作：回溯、房间、标记、typing、登出
  actions_extra.go   Session 动作：邀请、用户目录、置顶、编辑历史、上下文跳转等
  actions_rooms.go   Session 动作：权限校验、房间设置读写、别名/空间/升级
  accounts.go        多账号账本与会话文件命名
  media.go           mxc 解析、媒体上传/下载、认证媒体端点回退
  attachment.go      附件发送、附件下载与解密
  crypto.go          Olm/Megolm 状态机、事件加解密、房间状态
  crypto_extra.go    交叉签名、SSSS 恢复密钥、密钥备份恢复、密钥请求
  crypto_backup.go   密钥备份写入端与设备自签名验证
  cryptostore.go     加密状态的 pickle 持久化（纯文件，0600）
  persist.go         本地消息历史落盘（原子写，0600）
  model.go           协议无关的数据结构（Room / Message / Attachment / State）
  store.go           线程安全状态、/sync 折叠、乐观发送、未读、解密钩子
  store_extra.go     富事件折叠、历史合并、搜索、恢复、持久化节流
  session.go         /sync 长轮询、退避重试、发送与已读
  demo.go            离线示例数据（走同一条 ApplySync 路径）
panel/
  view.go            widget 树、布局、选择与滚动状态、快捷键
  surface.go         自定义绘制：圆角、气泡、头像、文字换行
  overlay.go         统一浮层框架（菜单/搜索/房间/账号/加密/预览/多行编辑）
  overlay_actions.go 浮层动作与房间、消息操作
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
  theme.go           配色与时间格式化
  visual_test.go     离屏真实渲染 + 截图
  interaction_test.go 滚动、按钮命中区域等交互回归
```

界面不是在 GoUI 里加控件，而是用它的 `widget.Base` / `render.CommandBuffer` / `TextRenderer` 写了三个自定义 surface，再用 `SetLayout` 精确摆放。浮层沿用同一模式：自定义 surface 画框架和列表，库控件（`Input` / `TextArea` / `FilePicker` / `Button`）只负责输入与焦点。这样气泡、圆角头像、未读胶囊这些 Telegram 特有的材质能用库本身的字体度量、裁剪和 z-order，不会和内置控件打架。

字体管线默认用灰度覆盖率图集；加 `-sdf` 时字体引擎改生成 SDF 距离场，图集在写入纹理前解码回覆盖率，所以 Metal / Vulkan / GL / DX / Godot 共用同一套文字着色器，不需要为每个后端准备第二套 shader。两种格式必须一致配置，不一致时启动会直接报错而不是画出糊字。

## 开发常用命令

```bash
make fmt                      # gofmt -tags goolm ./...
make vet
make test                     # 协议 + 加密 + 媒体 + 状态 + 布局 + 交互
make race                     # 并发检查
go test -tags goolm ./panel -run TestVisual -count=1   # 重新生成截图
make build
```

视觉测试会用真实的离屏窗口、渲染后端和字体引擎跑一帧，截图存在 `panel/testdata/screenshots/`：

- `telegram_layout.png` — 1280×800 三栏完整布局
- `telegram_narrow.png` — 900×640，右栏自动收起
- `telegram_sdf.png` — 1280×800，开启 SDF 字形图集后的同一布局
- `telegram_picker.png` — 1280×800，附件选择器浮层（用固定 fixture 目录）

测试还会检查三个栏都不是空白、`computeFrame` 在各尺寸下不产生负宽度、气泡底部锚定正确、滚轮方向和按钮命中区域正确。

macOS AppKit 偶发报「NSWindow 只能在主线程实例化」，这是测试窗口在非主线程创建时的平台限制，`-race` 下更容易触发。`make race` 因此分三步：`matrix` 包全程 `-race`、`panel` 的非视觉测试 `-race`、视觉测试不加 `-race`；纯状态测试不创建窗口，不会触发该问题。视觉测试偶发崩溃时重跑一次即可。

## 现在涵盖的 Matrix 能力

`/login`（含 `/login` flows 探测）、`/account/whoami`、`/logout`、`/sync`（join / invite / leave、state、timeline、typing、未读计数、account_data 的 `m.direct`、`to_device`、`device_lists`、一次性密钥计数）、
`/rooms/{roomId}/send/{eventType}/{txnId}`、`/rooms/{roomId}/messages|joined_members|invite|kick|ban|unban|leave|forget|redact|state|typing|tags|read_markers|report|context|relations|event`、
`/createRoom`、`/join/{idOrAlias}`、`/publicRooms`（含 `server` / `since` 分页）、`/joined_rooms`、`/user/{userId}/account_data|rooms/.../account_data|tags`、`/pushrules/`、`/user_directory/search`、`/profile/{userId}`（含 `displayname` / `avatar_url` 写入）、`/presence/{userId}/status`（读与写）、
`/keys/*`、`/sendToDevice`、`/room_keys/keys`、`/_matrix/media/v3/upload`、`/_matrix/client/v1/media/download|thumbnail`。

房间治理另有一组端点：`/rooms/{roomId}/state`（完整状态）、`/rooms/{roomId}/state/{eventType}[/{stateKey}]`、`/rooms/{roomId}/upgrade`、`/rooms/{roomId}/hierarchy` 的稳定化路径 **`/_matrix/client/v1/rooms/{roomId}/hierarchy`**（MSC2946 不在 v3 前缀下）、`/directory/list/room/{roomId}`、`/directory/room/{alias}`、`/publicRooms`、`/knock/{roomIdOrAlias}`、`/capabilities`、`/versions` 派生可用房间版本。

事件类型：`m.text` / `m.image` / `m.file` / `m.audio` / `m.video` / `m.sticker`、`m.room.encrypted`、`m.room.message`、`m.room.encryption`、`m.room.topic`、`m.room.avatar`、`m.room.pinned_events`、`m.reaction`、`m.room.redaction`、`m.replace` / `m.in_reply_to` / `m.annotation` 关系、`m.receipt`、`m.tag`、`m.room_key_request`；治理状态包括 `m.room.create`、`m.room.power_levels`、`m.room.join_rules`、`m.room.history_visibility`、`m.room.guest_access`、`m.room.canonical_alias`、`m.room.tombstone`、`m.space.parent` / `m.space.child`。

`/sync` 的响应只解析需要的字段，状态由 `Store` 折叠成一份 detached 快照给 UI 读；网络 goroutine 和渲染线程互不持锁。几个容易踩坑的协议细节已经处理（多数是真 homeserver 上验证出来的）：

- 每次轮询都带**同一个 filter**（限制 timeline、排除 presence 和 push rules），不能只在首次 sync 传，否则后续会悄悄切回服务端默认 filter。
- **首次 `/sync` 必须是 `timeout=0` 的立即轮询**：带 `since` 为空的 30 秒长轮询会被服务端当成「等新事件」，只返回等待期间变化的房间，导致加密状态和成员缺失。
- `m.direct` 是私聊唯一的持久标记：`is_direct` 创建参数不会由服务端保存，只有 account_data 会。创建私聊时由客户端合并写入。
- typing 是只在变化时下发的 EDU，房间因别的原因出现在 `rooms.join` 时不能清掉上一次的「正在输入」。
- `/sync` 回显通过 `unsigned.transaction_id` 和本地 txn id 去重；长轮询可能比 `/send` 响应更早收到回显，此时回显仍要作为正常消息渲染。
- `M_LIMIT_EXCEEDED` 按 `retry_after_ms` 重试，发送复用同一个 txn id 保持幂等；`M_UNKNOWN_TOKEN` 停止轮询并提示重新登录。同样的限流重试也用在**幂等 PUT** 上：发送有 txn id、state 事件按 `(type, state_key)` 唯一、资料和 presence 写入可重复，因此状态写、资料写连续触发 429 时不会直接失败。
- 已读标记只使用服务端事件 ID，乐观的 `local:` 行不会发出必失败的请求；`/read_markers` 会同时写 `m.read` 与 `m.fully_read`，不能再用 account_data 写 `m.fully_read`（Synapse 会回 `M_BAD_JSON` 405）。
- `m.receipt` 是增量 EDU，只更新提到的用户，不能因为房间因其它原因出现在 `rooms.join` 就清空旧回执；`m.tag` 和 `m.room.pinned_events` 分别在房间 account_data 与 state 里同步。
- `/relations` 是可选 MSC，部分 homeserver 返回 `M_UNRECOGNIZED` 404，编辑历史会先读本地版本、再退回 `/event` 取原文，不强依赖该端点。
- **认证媒体（MSC3916 / Matrix 1.11）**：新版服务端把新上传的媒体标成 `authenticated`，旧的 `/_matrix/media/v3/download` 会返回 404；必须优先用 `/_matrix/client/v1/media/download`，仅在端点不存在时回退旧路径。
- **新 Olm account 必须在首次启动时立即持久化并上传设备密钥**：mautrix 的 `OlmMachine.Load()` 只在内存里造 account，只有 `ShareKeys` 会写回 store；而 `/sync` 的一次性密钥数可能长期高于补充阈值。若等 `/sync` 触发，每次重启都会给同一个 `device_id` 换一把 identity key，服务端仍广播旧的那把，结果就是 to-device 事件「不含本设备密文」、消息永远解不出来。客户端在 `NewCrypto` 里检测 store 无 account 就直接 `ShareKeys`，损坏的状态会在启动阶段明确报错而不是静默降级。

### 媒体

`m.image` / `m.video` / `m.audio` / `m.file` 都能收发，事件里的 `url`、`file`（加密附件）、`info`、`filename`、缩略图都会解析。上传后乐观回显会替换成真实的附件元数据，因为 `/send` 回显会被事件 ID 去重、不会再走一遍解析。下载统一得到明文字节：加密附件用 `file` 里的 JWK/IV 解密并校验 SHA-256，加密缩略图用 `thumbnail_file` 里**独立**的密钥解密（不能复用原文件的密钥）。未启用 E2EE 时遇到加密附件会明确报错，不会把密文当明文保存。图片缩略图、头像和大图预览共用一份有上限（64 张）的 GPU 纹理缓存，解码失败会记住而不是每帧重复下载。

### 历史与本地状态

`/messages` 按 `prev_batch` / `end` 分页，历史行解密后合并进 `Store` 并按时间排序、按事件 ID 去重；富事件（编辑、撤回、表情）在 `/sync` 和 `/messages` 上走同一套折叠逻辑。快照写入是原子替换且节流（默认 2 秒一次，退出时强制落盘），`since`、分页游标、房间标记都会一起保存。`-logout` 会撤销服务端令牌并清掉本地历史。

置顶用 `m.favourite` 房间标签，免打扰用一条 `m.push_rules` override 规则；两者都先乐观更新本地行，服务端失败则回滚。精确成员数由 `/joined_members` 覆盖 `/sync` 的估算值。

`/context/{eventId}` 用来跳到某条历史消息附近，合并结果时保留原有分页游标；`m.room.pinned_events` 用 read-modify-write 更新并派生每行的「置顶」标记。编辑折叠会留下旧版本（编辑历史），撤回会带上 `reason`，`m.receipt` 派生「已读 N」，这些都在 `Store` 的快照里算好给 UI，不需要额外请求。

### 端到端加密

`m.megolm.v1.aes-sha2`：`/keys/upload|query|claim`、to-device `m.room_key`、设备列表变更、出站 Megolm 会话共享、事件加解密都已接通。加密房间的文本、附件、回复、编辑和表情都先加密再发送（附件密文上传、明文事件封进 `m.room.encrypted`），收到的加密事件在折叠进 `Store` **之前**解密，复用普通消息的渲染路径。密钥材料 pickle 后落盘，重启可继续解密；解密失败显示明确占位而不是空白气泡。

进阶能力：解密缺会话时会在 store 锁释放后向本账号其它设备发 `m.room_key_request`（mautrix 已在 `ProcessSyncResponse` 里处理收到的请求并按信任策略回应）；可以生成并发布交叉签名密钥（需要 UIA 时用本次进程内存里的密码，不落盘）、导出/导入 SSSS 恢复密钥与密钥种子、查看设备信任状态、用自签名密钥验证本账号的某台设备。恢复密钥只保存在内存，不写入磁盘。

密钥备份**双向**可用：恢复侧读取 SSSS 里的 `m.megolm_backup.v1` 并导入历史 Megolm 会话；写入侧会准备备份密钥（没有就生成并写进 SSSS）、创建或复用由 master key 签名的备份版本、用 `backup.EncryptSessionData` 加密会话密钥后 PUT `/room_keys/keys`，上传成功给本地入站会话打上版本标记。重复执行是幂等的。

`matrix/crypto.go`、`crypto_extra.go` 与 `crypto_backup.go` 是唯一知道加密的模块；`Store` 只暴露一个 decryptor 钩子，`Session` 只在发送时判断房间是否加密。加密房间状态、成员和设备共享列表由 `/sync` 的 state 与 timeline 共同维护（lazy_load_members 下成员事件常常只在 timeline 出现）。

### 房间治理

`m.room.power_levels` 折叠成 `Room.Power`（`ban` / `kick` / `invite` / `redact` / `state_default` / `events_default` / `users_default` / `events` / `users` / `notifications`），`Store.Snapshot()` 会深拷贝它和治理字段，UI 拿到的始终是 detached 快照。`/sync` 是增量，设置面板因此会先拉 `/rooms/{id}/state` 再合并（`ApplyRoomState`），避免只看到本轮 sync 变化的那一两个 state 事件。旧持久化快照恢复时会补上 `DefaultPowerLevels()`，不会因为缺字段把所有人当成 0 权限。

权限判定统一走 `PowerLevels.Needed` / `Can` / `CanState` 和 `Room.EffectivePower`：`Session.CanManage`、`SetUserPower`、`UpdatePowerThreshold`、`WriteRoomState` 都在发请求之前本地拦截，权限不足直接提示而不是发一个注定 `M_FORBIDDEN` 的请求。权限等级和门槛写入用 read-modify-write，并且不允许把别人设得高于自己、也不允许改动同级或更高权限的成员。

几个真机上验证出来的坑：

- **新版 room version（如 v12）会把创建者从 `power_levels.users` 里省略，但服务端仍按 100 授权。** 按 `users_default` 判断会把所有管理操作都判成「无权限」；`EffectivePower` 让显式 entry 优先，否则创建者隐含 100。
- **空间层级用 `/_matrix/client/v1/rooms/{roomId}/hierarchy`**，不是 v3 前缀，写成 v3 会拿到 `M_UNRECOGNIZED (404)`。
- **`/directory/list/room/{id}` 写 `public` 可能被服务端拒绝**（Synapse 默认 `room_list_publication_rules` 为空，创建房间时带 `visibility=public` 也不等于已发布到目录）。读取、取消发布仍可正常工作，测试里会容忍该限制。
- `m.room.canonical_alias` 的 `alt_aliases`、tombstone 的 `replacement_room`、空间父子关系都折叠进 `Room`，并派生出系统消息（例如「房间已升级」），设置面板可以直接跳到升级后的房间。
- `m.room.power_levels` 等 state 事件的写入是幂等 PUT，走统一的 `retry_after_ms` 重试；`CreateRoomEx` 支持 `preset` / `visibility` / `creation_content.type=m.space` / `initial_state` 写加密与初始权限，简单创建仍走原来的 `CreateRoom`。

## 用真实 homeserver 联调

`matrix/integration_test.go` 跑基础链路；`matrix/real_features_test.go` 跑加密房间 + 媒体的完整链路（创建加密房间 → 两设备密钥交换 → 加密文本 → 线上确认为密文 → 加密附件 → 明文附件 → 重启密钥后仍能解密），以及 `TestRealCrossSigning`（UIA 交叉签名 → 恢复密钥导入 → 密钥种子导出导入 → 设备信任列表）；`matrix/real_second_wave_test.go` 跑邀请/举报/置顶/资料/presence/上下文跳转/编辑历史等协议端点；`matrix/real_key_backup_test.go` 跑密钥备份写入端与幂等性；`matrix/real_rooms_test.go` 的 `TestRealRoomGovernance` 跑群治理链路（公开房间 → 目录可见性 → 完整 state / 权限等级 → join rules / history visibility / guest access → 别名生命周期 → 权限判定与升降级 → 封禁列表 → 设置加载 → 房间版本 / 空间层级）。默认全部跳过，指向可丢弃的测试服务器即可：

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

# 群治理回归只需要一个 token
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN=<token> \
go test -tags goolm ./matrix -run TestRealRoomGovernance -v
```

基础链路也可以设 `MATRIX_TEST_TOKEN` 复用已有设备直登，避免共享测试服务器反复 `/login` 触发限流；登录本身会按 `retry_after_ms` 重试。测试里的建房间/加入会按 `retry_after_ms` 重试，但同一对设备短时间内反复跑仍会耗尽 Synapse 的房间创建配额，这种情况下换一对新设备或可丢弃的服务器即可。state 目录按 `device_id` 分，同一设备反复跑必须复用同一目录；如果删了它而服务端仍登记该设备的旧密钥，启动时会直接报一次性密钥冲突，这是状态损坏的明确信号，换新设备重跑即可。

全套 `TestReal*` 连跑会连续写 state、资料和 presence，客户端的幂等 PUT 会按 `retry_after_ms` 自动重试，所以 `-run '^TestReal'` 也能整体通过。`TestRealRoomGovernance` 在 Synapse 默认配置下会记一条「服务端不允许发布到目录」，这不是客户端失败：要测发布端点需给该服务器配置 `room_list_publication_rules`。空间层级端点走 `/_matrix/client/v1/.../hierarchy`，用 Synapse 源码里的 `PATTERNS` 核对过稳定化后的路径。

## 剩余边界

- 设备验证走的是交叉签名（用自签名密钥验证本账号某台设备），**没有交互式 SAS/emoji 验证流程**；信任状态可以列出并签名，但不能在两台设备间走完整的 emoji 比对。
- 富文本只做 HTML → 纯文本压平 + 纯文本 URL 高亮，不渲染多样式文字、内联图片或代码块。
- 没有音视频内嵌播放、上传进度/取消、粘贴或拖拽发送；点击附件一律预览或保存到 `~/Downloads`。
- 没有线程（thread）、推送规则编辑 UI、消息本地全文索引（搜索是内存里对已保留行的扫描）、消息本地加密存储。
- read receipt 只显示「已读 N」人数，没有头像列表；编辑历史是文本版本列表，没有逐版本 diff；房间目录支持 `next_batch` 分页但没有完整的目录筛选 UI。
- 房间治理的读取与写入都已覆盖，但 `restricted` 加入规则只能切换、不能编辑 `allowed` 空间清单；空间父子关系只能逐条添加和浏览层级，没有批量或拖拽式管理界面。
- 演示模式的示例会话和自动回复只是为了看布局，不代表真实服务器行为。
