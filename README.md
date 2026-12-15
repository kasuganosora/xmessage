# Matrix Client

一个用 [GoUI](https://github.com/kasuganosora/ui) 写的桌面 Matrix 客户端，界面仿照 Telegram 的三栏布局。

- 左边：搜索框 + 会话列表（头像、置顶、未读、免打扰、最后一条消息）
- 中间：消息气泡流（日期分隔、发送者、时间、已发送标记、附件卡片）+ 输入框
- 右边：会话详情（成员、主题、类型、加密、置顶/通知开关、标记已读）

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
# 用密码登录（只用来换 token，密码不会写进磁盘）
go run -tags goolm . -homeserver https://example.org -user @me:example.org -password '你的密码'

# 或者直接用 access token
go run -tags goolm . -homeserver https://example.org -token '你的 token'
```

登录成功后，token 和设备 ID 会存到系统配置目录下的 `matrix-client/session.json`（权限 `0600`），下次直接 `make run` 就能接着用。加密密钥另存在 `matrix-client/crypto/<设备标识>.json` 和同名 `.key`（都是 `0600`）：Olm 会话用 pickle key 加密后落盘，重启不会丢历史消息的解密能力，`-logout` 不会删除它们。丢了密钥文件而 token 还在时，服务端会拒绝为新 Olm 账户重复上传一次性密钥，此时需要重新登录换一台设备。

要退出登录：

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
| `-logout` | 删除已保存的 token 后退出 |
| `-backend` | 渲染后端：`auto`（默认）/ `metal` / `vulkan` / `gl` |
| `-sdf` | 字形走 SDF 距离场图集（默认灰度覆盖率图集） |
| `-width` / `-height` | 窗口大小，默认 1280×800 |
| `-no-e2ee` | 关闭端到端加密（加密房间会显示「无法解密」，排查用） |

## 界面能做什么

- 左侧搜索框实时过滤会话；滚轮滚动列表；点击切换会话（顺带清未读）
- 右侧详情可以置顶会话、开关消息通知、标记已读
- 中间输入框回车或点「发送」发消息：先显示乐观回显，服务器确认后替换成真实事件，失败会标红
- 输入框右侧 `＋` 打开文件选择器（只读目录浏览，根目录是用户主目录），选中后上传并发送；演示模式不发送
- 附件气泡显示文件名、大小和图片缩略图；点击气泡把原文件（或解密后的原文件）存到 `~/Downloads`，同名文件自动加序号，不会覆盖
- 中间右上角 `⋯` 可以收起/展开右栏；窗口窄于 1040 时右栏自动收起
- 底部状态栏显示连接状态（演示 / 已连接 / 连接中断 / 连接中）

## 目录结构

```
main.go              参数、登录、会话保存、启动窗口、加密初始化
Makefile             固化 -tags goolm 的构建/测试命令
matrix/
  client.go          Matrix Client-Server API 的一个小子集
  media.go           mxc 解析、媒体上传/下载、认证媒体端点回退
  attachment.go      附件发送、附件下载与解密
  crypto.go          Olm/Megolm 状态机、事件加解密、房间状态
  cryptostore.go     加密状态的 pickle 持久化（纯文件，0600）
  model.go           协议无关的数据结构（Room / Message / Attachment / State）
  store.go           线程安全状态、/sync 折叠、乐观发送、未读、解密钩子
  session.go         /sync 长轮询、退避重试、发送与已读
  demo.go            离线示例数据（走同一条 ApplySync 路径）
panel/
  view.go            widget 树、布局、选择与滚动状态
  surface.go         自定义绘制：圆角、气泡、头像、文字换行
  media_ui.go        附件卡片、缩略图纹理、气泡命中、下载保存
  picker_ui.go       文件选择器浮层
  files.go           只读目录源、下载路径防覆盖
  roomlist.go        左栏会话列表
  conversation.go    中间气泡流
  detail.go          右栏详情与动作
  theme.go           配色与时间格式化
  visual_test.go     离屏真实渲染 + 截图
  interaction_test.go 滚动、按钮命中区域等交互回归
```

界面不是在 GoUI 里加控件，而是用它的 `widget.Base` / `render.CommandBuffer` / `TextRenderer` 写了三个自定义 surface，再用 `SetLayout` 精确摆放。这样气泡、圆角头像、未读胶囊这些 Telegram 特有的材质能用库本身的字体度量、裁剪和 z-order，不会和内置控件打架。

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

## 现在涵盖的 Matrix 能力

`/login`、`/account/whoami`、`/sync`（join / invite / leave、state、timeline、typing、未读计数、account_data 的 `m.direct`、`to_device`、`device_lists`、一次性密钥计数）、
`/rooms/{roomId}/send/{eventType}/{txnId}`、`/joined_rooms`、`/read_markers`、`/keys/*`、`/sendToDevice`、`/_matrix/media/v3/upload`、`/_matrix/client/v1/media/download|thumbnail`。

`/sync` 的响应只解析需要的字段，状态由 `Store` 折叠成一份 detached 快照给 UI 读；网络 goroutine 和渲染线程互不持锁。几个容易踩坑的协议细节已经处理（多数是真 homeserver 上验证出来的）：

- 每次轮询都带**同一个 filter**（限制 timeline、排除 presence 和 push rules），不能只在首次 sync 传，否则后续会悄悄切回服务端默认 filter。
- **首次 `/sync` 必须是 `timeout=0` 的立即轮询**：带 `since` 为空的 30 秒长轮询会被服务端当成「等新事件」，只返回等待期间变化的房间，导致加密状态和成员缺失。
- `m.direct` 是私聊唯一的持久标记：`is_direct` 创建参数不会由服务端保存，只有 account_data 会。
- typing 是只在变化时下发的 EDU，房间因别的原因出现在 `rooms.join` 时不能清掉上一次的「正在输入」。
- `/sync` 回显通过 `unsigned.transaction_id` 和本地 txn id 去重；长轮询可能比 `/send` 响应更早收到回显，此时回显仍要作为正常消息渲染。
- `M_LIMIT_EXCEEDED` 按 `retry_after_ms` 重试，发送复用同一个 txn id 保持幂等；`M_UNKNOWN_TOKEN` 停止轮询并提示重新登录。
- 已读标记只使用服务端事件 ID，乐观的 `local:` 行不会发出必失败的请求。
- **认证媒体（MSC3916 / Matrix 1.11）**：新版服务端把新上传的媒体标成 `authenticated`，旧的 `/_matrix/media/v3/download` 会返回 404；必须优先用 `/_matrix/client/v1/media/download`，仅在端点不存在时回退旧路径。

### 媒体

`m.image` / `m.video` / `m.audio` / `m.file` 都能收发，事件里的 `url`、`file`（加密附件）、`info`、`filename`、缩略图都会解析。上传后乐观回显会替换成真实的附件元数据，因为 `/send` 回显会被事件 ID 去重、不会再走一遍解析。下载统一得到明文字节：加密附件用 `file` 里的 JWK/IV 解密并校验 SHA-256，加密缩略图用 `thumbnail_file` 里**独立**的密钥解密（不能复用原文件的密钥）。未启用 E2EE 时遇到加密附件会明确报错，不会把密文当明文保存。

### 端到端加密

`m.megolm.v1.aes-sha2`：`/keys/upload|query|claim`、to-device `m.room_key`、设备列表变更、出站 Megolm 会话共享、事件加解密都已接通。加密房间的文本和附件都先加密再发送（附件密文上传、明文事件封进 `m.room.encrypted`），收到的加密事件在折叠进 `Store` **之前**解密，复用普通消息的渲染路径。密钥材料 pickle 后落盘，重启可继续解密；解密失败显示明确占位而不是空白气泡。

`matrix/crypto.go` 是唯一知道加密的模块；`Store` 只暴露一个 decryptor 钩子，`Session` 只在发送时判断房间是否加密。加密房间状态、成员和设备共享列表由 `/sync` 的 state 与 timeline 共同维护（lazy_load_members 下成员事件常常只在 timeline 出现）。

## 用真实 homeserver 联调

`matrix/integration_test.go` 跑基础链路；`matrix/real_features_test.go` 跑加密房间 + 媒体的完整链路（创建加密房间 → 两设备密钥交换 → 加密文本 → 线上确认为密文 → 加密附件 → 明文附件 → 重启密钥后仍能解密）。两者默认跳过，指向可丢弃的测试服务器即可：

```bash
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_USER=some-user MATRIX_TEST_PASSWORD=some-password \
go test -tags goolm ./matrix -run TestRealHomeserver -v

# 用一对 token，或一对 用户名/密码；state 目录按 device_id 分，可复用，
# 避免同一设备重复生成 Olm 账户导致服务端一次性密钥对不上
MATRIX_TEST_HOMESERVER=http://example.internal:8008 \
MATRIX_TEST_TOKEN_A=<token-a> MATRIX_TEST_TOKEN_B=<token-b> \
MATRIX_TEST_STATE_DIR=/tmp/matrix-e2ee-state \
go test -tags goolm ./matrix -run TestRealMediaAndE2EE -v
```

基础链路也可以设 `MATRIX_TEST_TOKEN` 复用已有设备直登，避免共享测试服务器反复 `/login` 触发限流；登录本身会按 `retry_after_ms` 重试。测试里的建房间/加入会按 `retry_after_ms` 重试，但同一对设备短时间内反复跑仍会耗尽 Synapse 的房间创建配额，这种情况下换一对新设备或可丢弃的服务器即可。

## 暂时没做

交叉签名与设备验证 UI、密钥备份 / SSSS 恢复、密钥导出导入、房间目录与邀请/加入、消息编辑与撤回、reactions、推送、多账号、消息本地持久化与全文搜索、`/messages` 回溯 timeline gap。断线时靠 `/sync` 的 `since` 续传，重启后不会保留历史消息（但加密密钥会保留）。

成员数和 display name 只来自 `/sync` 里看得见的 `m.room.member` 事件；timeline 有 limit 30，所以老成员可能没被计入，需要精确人数时得补 `/joined_members`。

演示模式的示例会话和自动回复只是为了看布局，不代表真实服务器行为。
