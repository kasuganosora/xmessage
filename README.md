# Matrix Client

一个用 [GoUI](https://github.com/kasuganosora/ui) 写的桌面 Matrix 客户端，界面仿照 Telegram 的三栏布局。

- 左边：搜索框 + 会话列表（头像、置顶、未读、免打扰、最后一条消息）
- 中间：消息气泡流（日期分隔、发送者、时间、已发送标记）+ 输入框
- 右边：会话详情（成员、主题、类型、加密、置顶/通知开关、标记已读）

协议和界面是分开的：`matrix/` 只管网络和状态，`panel/` 只管画界面，根目录 `main.go` 只负责参数和窗口。

## 先跑起来

需要 Go 1.25+。GoUI 通过 Go 模块拉取（`github.com/kasuganosora/ui v0.4.7`），不用自己准备源码：

```bash
git clone git@github.com:kasuganosora/xmessage.git
cd xmessage
go run .                 # 没有任何凭据时自动进入演示模式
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
go run . -homeserver https://example.org -user @me:example.org -password '你的密码'

# 或者直接用 access token
go run . -homeserver https://example.org -token '你的 token'
```

登录成功后，token 会存到系统配置目录下的 `matrix-client/session.json`（权限 `0600`），下次直接 `go run .` 就能接着用。要退出登录：

```bash
go run . -logout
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

## 界面能做什么

- 左侧搜索框实时过滤会话；滚轮滚动列表；点击切换会话（顺带清未读）
- 右侧详情可以置顶会话、开关消息通知、标记已读
- 中间输入框回车或点「发送」发消息：先显示乐观回显，服务器确认后替换成真实事件，失败会标红
- 中间右上角 `⋯` 可以收起/展开右栏；窗口窄于 1040 时右栏自动收起
- 底部状态栏显示连接状态（演示 / 已连接 / 连接中断 / 连接中）

## 目录结构

```
main.go              参数、登录、会话保存、启动窗口
matrix/
  client.go          Matrix Client-Server API 的一个小子集
  model.go           协议无关的数据结构（Room / Message / State）
  store.go           线程安全状态、/sync 折叠、乐观发送、未读
  session.go         /sync 长轮询、退避重试、发送与已读
  demo.go            离线示例数据（走同一条 ApplySync 路径）
panel/
  view.go            widget 树、布局、选择与滚动状态
  surface.go         自定义绘制：圆角、气泡、头像、文字换行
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
gofmt -w .
go vet ./...
go test ./...                  # 协议 + 状态 + 布局 + 交互
go test -race ./...            # 并发检查
go test ./panel -run TestVisual -count=1   # 重新生成截图
go build ./...
```

视觉测试会用真实的离屏窗口、渲染后端和字体引擎跑一帧，截图存在 `panel/testdata/screenshots/`：

- `telegram_layout.png` — 1280×800 三栏完整布局
- `telegram_narrow.png` — 900×640，右栏自动收起
- `telegram_sdf.png` — 1280×800，开启 SDF 字形图集后的同一布局

测试还会检查三个栏都不是空白、`computeFrame` 在各尺寸下不产生负宽度、气泡底部锚定正确、滚轮方向和按钮命中区域正确。

## 现在涵盖的 Matrix 能力

`/login`、`/account/whoami`、`/sync`（join / invite / leave、state、timeline、typing、未读计数）、
`/rooms/{roomId}/send/m.room.message/{txnId}`、`/joined_rooms`、`/read_markers`。

`/sync` 的响应只解析需要的字段，状态由 `Store` 折叠成一份 detached 快照给 UI 读；网络 goroutine 和渲染线程互不持锁。`/sync` 回显通过 `unsigned.transaction_id` 和本地 txn id 去重，乐观消息不会重复出现。

## 暂时没做

端到端加密（加密房间只显示标识，不解密）、图片/文件收发与 mxc 下载、房间目录与邀请/加入、消息编辑与撤回、 reactions、推送、多账号、消息本地持久化与全文搜索。断线时靠 `/sync` 的 `since` 续传，重启后不会保留历史消息。

演示模式的示例会话和自动回复只是为了看布局，不代表真实服务器行为。
