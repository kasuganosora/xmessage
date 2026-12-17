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

v0.4.7 起 GoUI 才有 `AppOptions.FontSDF` 和 Metal 文字覆盖率修复；更早版本会把覆盖率当成 SDF 阈值化，字会发虚、笔画缺角。macOS、Linux、Windows 三平台的编译与产物见下面的「跨平台构建与 CI」。

如果要同时改 GoUI 和本客户端，可在本地自建 `go.work` 指向同级的 `../ui`（该文件被 `.gitignore` 忽略，不会进仓库，也不会影响独立 clone）：

```
go 1.26.0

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
- 中间输入框回车或点「发送」发消息：先显示乐观回显，服务器确认后替换成真实事件，失败会标红；输入时会发 typing 通知。输入框支持 Markdown 子集（`**粗**` / `*斜*` / `` `代码` `` / `[文字](https://…)` / `> 引用` / `- 列表` / `| 表格 |` / ` ``` 围栏代码 `），发送时转成 `org.matrix.custom.html` 的 `formatted_body`，纯文本 fallback 与 HTML 压平结果严格一致；乐观行、回复、编辑（`m.new_content`）、话题回复都带格式，设置里可关闭
- `⇱` 展开多行编辑器（Enter 换行、点「发送」提交），`＋` 打开文件选择器（只读目录浏览），选中后上传并发送；演示模式不发送附件
- 附件气泡显示文件名、大小和图片缩略图；点击图片附件打开大图预览，非图片附件或预览里的「保存」把原文件（或解密后的原文件）存到 `~/Downloads`，同名自动加序号
- **右键消息**打开菜单：回复、编辑、撤回、👍 回应、复制文本、打开/保存附件、置顶/取消置顶、查看编辑历史、开启/查看话题、已读成员列表、用系统播放器播放、取消上传、载入附近消息、举报消息；撤回与编辑会在服务端成功后立即更新本地行
- 气泡渲染 `m.in_reply_to` 引用块、「已编辑」「置顶」「已读 N」「N 条回复」标记、撤回原因、`m.annotation` 表情胶囊；`org.matrix.custom.html` 在压平成纯文本（保留换行、解码实体）的**同一份文本**上派生逐字符样式：粗体、斜体、代码底色、引用/列表前缀、表格分隔符、代码块底色、内联图片占位和 `<a href>` 链接用颜色区分，文本里的裸 `http(s)://` 链接同样高亮且可点开系统浏览器；`mxc://` 内联图片点开大图预览；换行、绘制和链接命中检测共用一套布局
- 滚到最旧一条时自动用 `/messages` 向前翻页，视口位置保持不变；`/sync` 的 `limited` 时间线会用 `prev_batch` 补齐 gap；`/context` 跳转会把目标事件居中
- 右栏可以置顶会话、开关消息通知、标记已读（置顶写 `m.tag`，免打扰写 push rules，都会同步到服务端且失败回滚）；收到邀请时右栏直接给出「接受邀请 / 拒绝邀请」；底部五个按钮打开**搜索消息 / 房间与成员 / 账号 / 端到端加密 / 设置**
- 房间工具支持创建房间、创建加密房间、创建公开群、创建空间、发起私聊（同时写 `m.direct`）、加入房间/别名、申请加入（knock）、浏览公开房间目录（按 `next_batch` 翻页）、邀请成员、查看精确成员列表（点成员看资料、发起私聊、移出或封禁、设置权限）、用户目录搜索、待处理邀请、置顶消息列表、改房间名/主题、开启房间加密、离开房间
- **GUI 登录界面**：homeserver / 用户 / 密码 / access token 三种模式，登录 flows 探测与 SSO 提示、已保存账号切换、离线演示入口；令牌失效或登录失败不再直接退出，而是显示应用内登录表单，登录后运行时安装 Session / Crypto / Persister 并启动 `/sync`
- **应用设置界面**：浅色/深色主题、字号循环、桌面通知与通知预览、typing、自动已读、缩略图自动下载、SDF、E2EE、本地历史加密、**设置文件加密**、本地搜索索引、服务端通知规则编辑与**完整规则编辑器**、重置设置；设置文件 `0600`，原子替换，不含任何令牌或密钥
- **完整推送规则编辑器**：5 个 scope 循环切换，规则 ID / `pattern` / condition key / condition 值分别由输入框写入；条件支持 `event_match`、`contains_display_name`、`room_member_count`、`sender_notification_permission`，动作支持 `notify` / `dont_notify` / `highlight` / `sound` 的 `set_tweak`；保存走 `PUT /pushrules/global/{scope}/{ruleId}` 的完整 upsert，也能把已有自定义规则载入编辑。客户端先校验 scope、ID、pattern 与 conditions 的归属，避免发出注定被拒的组合
- **交互式 SAS / emoji 验证**：mautrix `verificationhelper` 与自己的 `/sync` 循环共用一份响应字节，用户资料页和加密工具都能发起；浮层显示 7 个 emoji、十进制数字，支持接受 / 开始 / 确认 / 取消 / 关闭
- **话题（thread）**：气泡上的「N 条回复 · N 条未读」和右键菜单打开话题浮层，读取 `/relations` 的 `m.thread` 结果并与本地折叠的回复合并、分页显示；回复带 `m.thread` 根关联、内层 `m.in_reply_to` 指向最新一条、规范要求的 fallback 引用与 `is_falling_back` 标记，主时间线不重复排版 fallback。`/sync` filter 打开 MSC3773 `unread_thread_notifications`，服务端给的每个话题未读/高亮数折叠进 `Store` 并在根消息气泡上显示；打开话题浮层会选最新一条话题事件发带 `thread_id` 的 `m.read` 回执并立即清掉本地 badge。浮层左下角是通知偏好按钮：MSC4306 的订阅查询 / 手动订阅 / 取消订阅，区分「自动订阅」与「手动订阅」，服务端没开启该实验能力时提示不可用而不影响话题本身
- **房间设置面板**：权限与管理员（成员等级 0/50/100、任意成员升降级、ban/kick/invite/redact/state_default/events_default/users_default 门槛）、加入方式、历史可见范围、访客访问、公开目录发布、受限空间名单（`allowed` 增删）、`knock_restricted`、空间层级批量管理（逗号分隔批量增删父子关系并写 `via`）与**拖拽式层级编辑器**、别名与空间层级（发布/删除/解析别名、主别名）、房间头像（mxc 地址）、房间标签、封禁列表、房间升级、忘记房间、完整状态事件、空间层级浏览与前往升级后的房间
- **拖拽式空间层级编辑器**：左栏列出已加入房间/空间（每页 6 个，可翻页），按住拖到右侧「子房间」或「父空间」区域即写 `m.space.child` / `m.space.parent` 并派生 `via`；父空间区域只接受空间类型房间，重复关联会被拦下。区域内每条关联有「×」命中区，点击写空 `{}` 内容删除关联。拖拽有浮动 ghost、一次只处理一个写入（`pending` 闸门），结果通过 UI 任务队列回写 `Store` 并刷新；提供「‹ 批量输入」回到原来的文本批量界面。拖拽事件绑在 overlay surface 的 `MouseDown` / `MouseMove` / `MouseUp` 上，落点后的合成 click 会被抑制
- **公开目录筛选面板**：服务器、关键词、房间类型（全部 / 只看空间 / 只看普通房间）、每页条数（10/20/50）四个独立控件，共用一个 `Input`（点哪个字段就放到哪一行），「应用筛选」把整组条件一次性发给 `/publicRooms`，翻页结果保留同一组筛选并在顶部留「⚙ 修改筛选」入口。房间类型走 `filter.room_types`：空间是 `["m.space"]`，普通房间是 `[null]`；原来的 `server=example.org 关键词` 单行输入仍作为快捷键保留
- 权限判定在客户端先做一遍：右栏显示「我的权限 + 加入方式」，设置行标注「可修改 / 需要更高权限」，权限不足直接提示而不是发一个注定 `M_FORBIDDEN` 的请求
- 通用结果浮层每页 6 行，带上一页/下一页按钮和页码，长成员列表/目录不会只显示前几行
- 加密工具列出本账号设备与信任状态，可生成交叉签名、导出/导入恢复密钥、导出/导入密钥种子、启用并上传密钥备份、验证本账号设备（自签名）、从线上密钥备份恢复历史会话密钥
- 账号工具列出已保存账号并切换（切换会带 `-account` 重启进程，每个账号有独立会话、历史和加密状态），也可登出当前账号
- **消息搜索双模式**：`Ctrl+F` 的搜索浮层默认走本地已加载消息（倒排表 / 线性扫描）并随输入实时过滤；第一行「模式」切到**服务端全文检索**后，可切换「当前房间 / 全部已加入房间」范围，点「搜索服务端历史」才发一次 `POST /search`（`room_events` 分类，按时间排序、每页 20 条、`next_batch` 翻页），命中后点结果用 `/context` 跳转并居中。服务端检索不会随每次按键发请求，关键词变了会提示重新检索；结果里的 `highlights` 命中词会显示在该行副标题
- 快捷键：`Ctrl+F` 搜索、`Ctrl+K` 房间工具、`Ctrl+,` 设置、`Ctrl+Shift+V` 从剪贴板读文件路径发送附件、`Esc` 关闭浮层；点浮层外的遮罩也能关闭
- 上传附件时中间栏按任务显示进度条，右键待发送的附件行可以单独取消该任务（取消后乐观行标记为失败）；房间工具支持「粘贴文件路径发送」（输入框留空就读剪贴板，也接受 `file://` 路径）
- **窗口级文件拖放**（macOS）：把 Finder 里的文件拖进窗口即可发送；宿主层用 purego 给 `NSWindow.contentView` 装了一个 `NSView` 运行时子类，注册 `NSFilenamesPboardType` / `public.file-url`，在 `draggingEntered:` / `performDragOperation:` 回调里读 pasteboard 并把路径送回 UI 任务队列。一次拖入多个文件进入并发上传队列（同时最多 4 个），目录、缺失路径和重复项会被过滤，单次最多 8 个；其它平台没有 AppKit 桥接，仍用文件选择器或粘贴路径
- 音视频附件右键「用系统播放器播放」走同一条（可能是加密的）下载链路写到临时目录后交给 `open` / `xdg-open`；「在应用内播放」则在聊天栏顶部钉一条播放器：播放 / 暂停 / 停止、已播时间与总时长、进度轨道，WAV 会按 RMS 算出 48 格波形，其它格式画平轨道。播放进程用 `afplay`（没有音频后端时由系统播放器接管），暂停/继续靠 `SIGSTOP` / `SIGCONT`，进程退出自动收起；没有 afplay 的平台降级为系统播放器并保留时间轴
- `formatted_body` 里的 `mxc://` 内联图片会把缩略图内嵌到气泡（复用有上限的纹理缓存，遵守「缩略图自动下载」开关），点击缩略图或 `[图片: …]` 占位都能开大图预览
- 上传支持**并发多任务**：每个任务有自己的 context、进度条和乐观行 txn id，右键某条待发送附件只取消那一条；拖入多个文件时最多同时 4 个上传，完成一个补一个，进度条最多显示 3 条并标注剩余数量
- 编辑历史每行给出与上一版本的词级 `+/-` diff；已读菜单列出读到该消息的成员并可点进用户资料；公开房间目录支持 `server=example.org 关键词` 组合筛选并跨页保留
- 新消息会发桌面通知（macOS 用 `osascript`，其它平台降级为应用内 toast）；私聊标题懒加载对方 presence
- 中间右上角 `⋯` 可以收起/展开右栏；窗口窄于 1040 时右栏自动收起
- 底部状态栏显示连接状态（演示 / 已连接 / 连接中断 / 连接中）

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
  theme.go           配色与时间格式化
  visual_test.go     离屏真实渲染 + 截图
  interaction_test.go 滚动、按钮命中区域等交互回归
```

界面不是在 GoUI 里加控件，而是用它的 `widget.Base` / `render.CommandBuffer` / `TextRenderer` 写了三个自定义 surface，再用 `SetLayout` 精确摆放。浮层沿用同一模式：自定义 surface 画框架和列表，库控件（`Input` / `TextArea` / `FilePicker` / `Button`）只负责输入与焦点。这样气泡、圆角头像、未读胶囊这些 Telegram 特有的材质能用库本身的字体度量、裁剪和 z-order，不会和内置控件打架。

字体管线默认用灰度覆盖率图集；加 `-sdf` 时字体引擎改生成 SDF 距离场，图集在写入纹理前解码回覆盖率，所以 Metal / Vulkan / GL / DX / Godot 共用同一套文字着色器，不需要为每个后端准备第二套 shader。两种格式必须一致配置，不一致时启动会直接报错而不是画出糊字。

## 开发常用命令

```bash
make fmt                      # gofmt -tags goolm ./...
make vet                     # 关闭 unsafeptr 分析器：AppKit 桥接要把 purego 返回的 C 地址转回指针读 C 字符串
make test                     # 协议 + 状态 + 视觉分三个进程跑，避免 AppKit 主线程限制
make race                     # 并发检查
go test -tags goolm ./panel -run TestVisual -count=1   # 重新生成截图
make build
make cross                    # 一次编出 5 个平台/架构产物到 dist/（见下节）
```

视觉测试会用真实的离屏窗口、渲染后端和字体引擎跑一帧，截图存在 `panel/testdata/screenshots/`：

- `telegram_layout.png` — 1280×800 三栏完整布局
- `telegram_narrow.png` — 900×640，右栏自动收起
- `telegram_sdf.png` — 1280×800，开启 SDF 字形图集后的同一布局
- `telegram_picker.png` — 1280×800，附件选择器浮层（用固定 fixture 目录）

测试还会检查三个栏都不是空白、`computeFrame` 在各尺寸下不产生负宽度、气泡底部锚定正确、滚轮方向和按钮命中区域正确。登录 / 设置 / 验证 / 话题 / 推送规则 / 空间批量管理 / 目录筛选 / 拖拽式层级编辑器 / 双模式搜索这些浮层用纯状态测试覆盖 rows、分页、按钮命中区域、输入控件跟随字段、拖拽手势落点、关闭时输入复位和动作分发，不额外生成截图。协议层用 `httptest` 锁住 wire shape（`/search` 的 `filter.rooms`、`/publicRooms` 的 `room_types`、`/pushrules` upsert、话题订阅与已读回执），异步 UI 回调统一断言「先 `postUI`、再由 `Layout` 消费」；`panel/ui_thread_test.go` 还做源码级守卫，解析每个 `go func` 字面量、禁止在 `postUI` 闭包之外直接读写 widget tree 或 UI 状态（worker 侧统一走 `toastAsync` / `openListAsync` / `setOverlayRowsAsync` / `markDirtyAsync`）；浮层结果还带 `ovSeq` 代次号，请求在浮层被关闭或替换后才返回时直接丢弃，不会把旧面板重新弹出；设置文件加密用临时目录验证密文形状、nonce 不复用、缺密钥/改密文的明确报错与明文回退。

视觉测试把演示数据的时钟和相对时间标签的时钟都固定到同一个时刻（`LoadDemoAt` + `labelNow`），所以连续跑两次得到的 PNG 是逐字节一致的；否则消息时间戳跟着 `time.Now()` 漂移，每次跑测试都会把 golden 改成一份新噪声。

需要离屏窗口的测试统一以 `TestVisual` 开头，`make test` / `make race` 会把它们单独放到一个进程里跑（AppKit 要求 `NSWindow` 在主线程实例化）。纯状态与命中区域测试用 `headlessEnv`：同一棵 widget tree、同一套 Layout，但不创建原生窗口和字体后端，所以 `-race` 下不会再撞上 AppKit 断言。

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

CI 里 `TestVisual` 只在 macOS 跑（要创建真实离屏窗口并比对截图），其它平台的 `panel` 非视觉用例靠 `headlessEnv` 全跑；`TestReal*` 真机用例默认 Skip，不进 CI。文件权限断言（`0600`）只在 POSIX 平台生效：Windows 的 Go `FileMode` 来自只读属性，只能给出 `0666` / `0444`，无法表达 owner-only 位；测试用 `panel/test_platform_test.go` 的 `requireOwnerOnlyPerm` / `isolateUserDirs` 统一处理平台差异。

## 现在涵盖的 Matrix 能力

`/login`（含 `/login` flows 探测）、`/account/whoami`、`/logout`、`/sync`（join / invite / leave、state、timeline、typing、未读计数、MSC3773 话题未读计数、account_data 的 `m.direct`、`to_device`、`device_lists`、一次性密钥计数）、
`/rooms/{roomId}/send/{eventType}/{txnId}`、`/rooms/{roomId}/messages|joined_members|invite|kick|ban|unban|leave|forget|redact|state|typing|tags|read_markers|report|context|relations|event`、
`/createRoom`、`/join/{idOrAlias}`、`/publicRooms`（含 `server` / `since` 分页与 `filter.generic_search_term` / `filter.room_types`）、`/search` 的 `room_events` 分类（`search_term` / `order_by` / `keys` / `filter.rooms` / `next_batch` / `highlights`）、`/joined_rooms`、`/user/{userId}/account_data|rooms/.../account_data|tags`、`/pushrules/`（含 `/pushrules/global/{scope}/{ruleId}` 的 `PUT` / `DELETE` 与 `/enabled`）、`/user_directory/search`、`/profile/{userId}`（含 `displayname` / `avatar_url` 写入）、`/presence/{userId}/status`（读与写）、
`/keys/*`、`/sendToDevice`、`/room_keys/keys`、`/_matrix/media/v3/upload`、`/_matrix/client/v1/media/download|thumbnail`。

话题通知另有一组端点：`/rooms/{roomId}/receipt/m.read/{eventId}` 的请求体带 `thread_id`（MSC3773 的话题级已读回执），以及 MSC4306 目前仍在不稳定前缀下的 `/_matrix/client/unstable/io.element.msc4306/rooms/{roomId}/thread/{rootId}/subscription` 的 `GET` / `PUT` / `DELETE`。`/versions` 的 `unstable_features["org.matrix.msc4306"]` 可以判断服务端是否启用；Synapse 的开关是 `experimental_features.msc4306_enabled`，`automatic` 字段是布尔值。

房间治理另有一组端点：`/rooms/{roomId}/state`（完整状态）、`/rooms/{roomId}/state/{eventType}[/{stateKey}]`、`/rooms/{roomId}/upgrade`、`/rooms/{roomId}/hierarchy` 的稳定化路径 **`/_matrix/client/v1/rooms/{roomId}/hierarchy`**（MSC2946 不在 v3 前缀下）、`/directory/list/room/{roomId}`、`/directory/room/{alias}`、`/publicRooms`、`/knock/{roomIdOrAlias}`、`/capabilities`、`/versions` 派生可用房间版本，以及**稳定化路径 `/_matrix/client/v1/rooms/{roomId}/relations/{eventId}[/{relType}]`**（MSC2675 / Matrix 1.10）；旧服务端只提供 v3 不稳定路径时按 `M_UNRECOGNIZED` 回退。

事件类型：`m.text` / `m.image` / `m.file` / `m.audio` / `m.video` / `m.sticker`、`org.matrix.custom.html` 的 `format` / `formatted_body`（含 `m.new_content.formatted_body`）、`m.room.encrypted`、`m.room.message`、`m.room.encryption`、`m.room.topic`、`m.room.avatar`、`m.room.pinned_events`、`m.reaction`、`m.room.redaction`、`m.replace` / `m.in_reply_to` / `m.annotation` / `m.thread` 关系（`m.thread` 带 `is_falling_back` 与内层 `m.in_reply_to`）、`m.receipt`、`m.tag`、`m.room_key_request`；治理状态包括 `m.room.create`、`m.room.power_levels`、`m.room.join_rules`（含 `restricted` / `knock_restricted` 的 `allowed` 空间清单）、`m.room.history_visibility`、`m.room.guest_access`、`m.room.canonical_alias`、`m.room.tombstone`、`m.space.parent` / `m.space.child`。

`/sync` 的响应只解析需要的字段，状态由 `Store` 折叠成一份 detached 快照给 UI 读；网络 goroutine 和渲染线程互不持锁。几个容易踩坑的协议细节已经处理（多数是真 homeserver 上验证出来的）：

- 每次轮询都带**同一个 filter**（限制 timeline、排除 presence 和 push rules），不能只在首次 sync 传，否则后续会悄悄切回服务端默认 filter。
- **首次 `/sync` 必须是 `timeout=0` 的立即轮询**：带 `since` 为空的 30 秒长轮询会被服务端当成「等新事件」，只返回等待期间变化的房间，导致加密状态和成员缺失。
- `m.direct` 是私聊唯一的持久标记：`is_direct` 创建参数不会由服务端保存，只有 account_data 会。创建私聊时由客户端合并写入。
- typing 是只在变化时下发的 EDU，房间因别的原因出现在 `rooms.join` 时不能清掉上一次的「正在输入」。
- `/sync` 回显通过 `unsigned.transaction_id` 和本地 txn id 去重；长轮询可能比 `/send` 响应更早收到回显，此时**就地**把乐观行解析成真实事件（补上事件 ID 与 `formatted_body`），不能删了行又丢掉回显，否则自己的消息会凭空消失。反过来 `/send` 先确认、`/sync` 后到时，按事件 ID 去重也要回填格式字段与回复目标。
- **`formatted_body` 必须与 `body` 压平后完全一致**：Matrix 要求 `formatted_body` 只是 `body` 的富文本表示，老客户端只看 fallback。列表 `- `、引用 `> `、表格 `| ` 这类块标记因此两边都保留为纯文本（HTML 侧 `>` 写成 `&gt;`），块级样式由渲染器从行前缀派生，而不是靠 `<ul>` / `<table>` 标签造出额外的空行或缩进。转换只允许 `http(s)://` 变成 `<a href>`，其余一律 `html.EscapeString`，不会把 composer 文本变成可注入的任意标签或属性。
- `M_LIMIT_EXCEEDED` 按 `retry_after_ms` 重试，发送复用同一个 txn id 保持幂等；`M_UNKNOWN_TOKEN` 停止轮询并提示重新登录。同样的限流重试也用在**幂等 PUT** 上：发送有 txn id、state 事件按 `(type, state_key)` 唯一、资料和 presence 写入可重复，因此状态写、资料写连续触发 429 时不会直接失败。
- 已读标记只使用服务端事件 ID，乐观的 `local:` 行不会发出必失败的请求；`/read_markers` 会同时写 `m.read` 与 `m.fully_read`，不能再用 account_data 写 `m.fully_read`（Synapse 会回 `M_BAD_JSON` 405）。
- `m.receipt` 是增量 EDU，只更新提到的用户，不能因为房间因其它原因出现在 `rooms.join` 就清空旧回执；`m.tag` 和 `m.room.pinned_events` 分别在房间 account_data 与 state 里同步。
- **`/relations` 在 Matrix 1.10 稳定化后只挂在 `/_matrix/client/v1` 前缀**：Synapse 1.167 对 v3 路径直接回 `M_UNRECOGNIZED`，只用 v3 会让编辑历史和话题永远退化成本地数据。客户端先试 v1 稳定路径，仅在该前缀回 `M_UNRECOGNIZED` 时退回 v3 不稳定路径（老服务端）。编辑历史仍会先读本地版本、再退回 `/event` 取原文，话题浮层也总能用本地折叠的回复先渲染。
- **`m.thread` 回复的 `event_id` 是话题根事件，不是被回复的那条**；内层 `m.in_reply_to` 才指向线程里最新一条。fallback 引用必须带 `is_falling_back: true`，支持线程的客户端要剥掉 `> ` 引用行，否则同一段话会显示两遍。
- **话题未读数要在 `/sync` filter 里显式要**：`room.timeline.unread_thread_notifications=true`（MSC3773）不给的话，Synapse 会把话题通知合并进主时间线未读数，客户端拿不到按 root 分的 `unread_thread_notifications`。对应的清未读也不能只发普通 `m.read`，要在 receipt 请求体里带 `thread_id`，且 `eventId` 必须真的属于该话题（用最新一条回复，没有回复就用根事件），否则 Synapse 回 `M_NOT_IN_THREAD`。
- **MSC4306 开启后未订阅的话题不会产生通知计数**：Synapse 只为订阅者评估话题内的 push actions。因此客户端把「订阅查询 → 手动订阅 / 取消订阅」做成话题浮层里的显式偏好；服务端没启用时 `M_UNRECOGNIZED` 会被翻译成「服务端不支持话题订阅」，404 `M_NOT_FOUND` 是正常的「未订阅」答案。GET 返回的 `automatic` 是布尔值而不是事件 ID，PUT 带 `automatic` 事件 ID 才是自动订阅，手动订阅只发 `{}`。
- **`/search` 的房间范围字段是 `room_events.filter.rooms`**：`room_ids` 是 `/sync` filter 的字段，写进搜索请求会被服务端**静默忽略**，结果变成搜索所有已加入房间（真 homeserver 上验证过）。`room_events` 的 `next_batch` 放在 category 里而不是查询参数；`count` 是总命中数，`highlights` 是整页的命中词列表，不是逐事件的。`M_UNRECOGNIZED` 会翻译成「服务端不支持全文检索」。
- **服务端 `/search` 只索引明文事件**：加密房间存的是 Megolm 密文，服务端搜不到正文；这类房间仍要靠本地已加载（解密后）消息的索引模式。
- **`/publicRooms` 的 `room_types` 用 `null` 表示普通房间**：`["m.space"]` 只返回空间，`[null]` 只返回非空间房间，两个条件必须与 `generic_search_term` 放在**同一个 `filter` 对象**里；`server` 和 `since` 走查询参数，其余走 POST body。房间只有被发布到目录（`/directory/list/room/{roomId}` 为 `public`）才会出现在结果里，Synapse 默认 `room_list_publication_rules` 会拒绝非管理员发布，此时目录筛选是空结果而不是客户端 bug。
- **`restricted` / `knock_restricted` 的 `allowed` 是 `[{"room_id": "..."}]` 对象数组**，不是字符串数组；切到非受限规则时必须整个去掉 `allowed`，删掉名单里最后一个空间也要同时把规则改成合法值（例如 `invite`）。
- **认证媒体（MSC3916 / Matrix 1.11）**：新版服务端把新上传的媒体标成 `authenticated`，旧的 `/_matrix/media/v3/download` 会返回 404；必须优先用 `/_matrix/client/v1/media/download`，仅在端点不存在时回退旧路径。
- **媒体上传必须带 `Content-Length`**：Go 的 `http.NewRequest` 只对 `*bytes.Reader` / `*bytes.Buffer` / `*strings.Reader` 推断长度；给上传套一层进度 reader 后会变成 chunked，Synapse 直接回 `M_UNKNOWN (400): Request must specify a Content-Length`。`doBytes` 因此对实现了 `Len() int` 的 body 补设 `req.ContentLength`，保证上传进度与取消不破坏上传本身。
- **新 Olm account 必须在首次启动时立即持久化并上传设备密钥**：mautrix 的 `OlmMachine.Load()` 只在内存里造 account，只有 `ShareKeys` 会写回 store；而 `/sync` 的一次性密钥数可能长期高于补充阈值。若等 `/sync` 触发，每次重启都会给同一个 `device_id` 换一把 identity key，服务端仍广播旧的那把，结果就是 to-device 事件「不含本设备密文」、消息永远解不出来。客户端在 `NewCrypto` 里检测 store 无 account 就直接 `ShareKeys`，损坏的状态会在启动阶段明确报错而不是静默降级。

### 媒体

`m.image` / `m.video` / `m.audio` / `m.file` 都能收发，事件里的 `url`、`file`（加密附件）、`info`、`filename`、缩略图都会解析。上传后乐观回显会替换成真实的附件元数据，因为 `/send` 回显会被事件 ID 去重、不会再走一遍解析。下载统一得到明文字节：加密附件用 `file` 里的 JWK/IV 解密并校验 SHA-256，加密缩略图用 `thumbnail_file` 里**独立**的密钥解密（不能复用原文件的密钥）。未启用 E2EE 时遇到加密附件会明确报错，不会把密文当明文保存。图片缩略图、头像和大图预览共用一份有上限（64 张）的 GPU 纹理缓存，解码失败会记住而不是每帧重复下载。

### 历史与本地状态

`/messages` 按 `prev_batch` / `end` 分页，历史行解密后合并进 `Store` 并按时间排序、按事件 ID 去重；富事件（编辑、撤回、表情）在 `/sync` 和 `/messages` 上走同一套折叠逻辑。快照写入是原子替换且节流（默认 2 秒一次，退出时强制落盘），`since`、分页游标、房间标记都会一起保存。`-logout` 会撤销服务端令牌并清掉本地历史。

置顶用 `m.favourite` 房间标签，免打扰用一条 `m.push_rules` override 规则；两者都先乐观更新本地行，服务端失败则回滚。精确成员数由 `/joined_members` 覆盖 `/sync` 的估算值。

本地历史可以用「本地历史加密」开关做 AES-GCM 加密落盘：密钥由会话令牌 SHA-256 派生、每次写入随机 nonce、密文与 nonce 以 base64 包在 version=2 的 envelope 里；令牌更换导致解密失败时会明确提示恢复方式，而不是把缓存当成空会话。设置里的「本地搜索索引」打开后，`Store` 维护一份派生倒排表（中文按二元切分），每次状态变更 bump 版本号、下次查询重建一次，最终仍用原文子串过滤保证与线性扫描结果一致；关闭即用线性扫描。

**设置文件加密**是另一条独立开关：打开后 `settings.json` 不再是明文 JSON，而是 version=2 的 AES-GCM envelope（随机 nonce、密文与 nonce 用 base64 编码），密钥是同目录 `settings.key` 里随机生成的 32 字节（也是 `0600`，首次加密保存时懒创建）。不能用登录令牌派生——设置在凭据就绪之前就要读，换令牌会让设置直接读不出来。加载时按文件形状自动识别明文 / 密文，缺密钥、密钥不匹配或密文被改动都会通过 `SettingsLoadError()` 明确报错并回退默认设置，不会伪装成「首次启动」；关闭开关则写回明文 JSON。写入一律走 `.tmp` + `os.Rename` 原子替换。

`/context/{eventId}` 用来跳到某条历史消息附近，合并结果时保留原有分页游标；`m.room.pinned_events` 用 read-modify-write 更新并派生每行的「置顶」标记。编辑折叠会留下旧版本（编辑历史），撤回会带上 `reason`，`m.receipt` 派生「已读 N」，这些都在 `Store` 的快照里算好给 UI，不需要额外请求。

### 端到端加密

`m.megolm.v1.aes-sha2`：`/keys/upload|query|claim`、to-device `m.room_key`、设备列表变更、出站 Megolm 会话共享、事件加解密都已接通。加密房间的文本、附件、回复、编辑和表情都先加密再发送（附件密文上传、明文事件封进 `m.room.encrypted`），收到的加密事件在折叠进 `Store` **之前**解密，复用普通消息的渲染路径。密钥材料 pickle 后落盘，重启可继续解密；解密失败显示明确占位而不是空白气泡。

进阶能力：解密缺会话时会在 store 锁释放后向本账号其它设备发 `m.room_key_request`（mautrix 已在 `ProcessSyncResponse` 里处理收到的请求并按信任策略回应）；可以生成并发布交叉签名密钥（需要 UIA 时用本次进程内存里的密码，不落盘）、导出/导入 SSSS 恢复密钥与密钥种子、查看设备信任状态、用自签名密钥验证本账号的某台设备。恢复密钥只保存在内存，不写入磁盘。

交互式 SAS/emoji 验证接的是 mautrix `verificationhelper`：它需要一个 `mautrix.DefaultSyncer`，因此 `mautrixCryptoAdapter` 把客户端自己的 `/sync` 响应（同一份字节）喂给 helper，而不是再开一条轮询。跨用户验证最后要用 user-signing 私钥签对方 master key，所以先导入 SSSS 恢复密钥；发起/接受/开始/确认前都会 `FetchKeys(..., true)` 刷新设备与交叉签名公钥，避免旧缓存导致 `unknown key ID`。同账号双设备自验证不依赖 user-signing key，真机测试走这条路。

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
- 空间父子关系删除靠写**空 `{}` 内容**的 `m.space.child` / `m.space.parent` state 事件，不是 DELETE；批量写入要给每条 `via` 服务器列表。`m.room.join_rules` 的 `allowed` 读写是 read-modify-write，服务端不提供单条增删。
- `m.room.power_levels` 等 state 事件的写入是幂等 PUT，走统一的 `retry_after_ms` 重试；`CreateRoomEx` 支持 `preset` / `visibility` / `creation_content.type=m.space` / `initial_state` 写加密与初始权限，简单创建仍走原来的 `CreateRoom`。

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

## 剩余边界

- 富文本排版仍不是完整 HTML 渲染器：没有多级列表缩进、列宽自适应表格或代码语法高亮；内联图片最多 3 张，且只有 WAV（8/16-bit PCM）能算出真实波形。
- 没有 push gateway 或移动端推送（本客户端只做桌面通知与服务端 push rules）；`coalesce` 动作和 MSC-level 条件扩展还没进编辑器。
- 话题浮层是 `/relations` 结果与本地折叠回复的合并；`ThreadCount` 只统计当前 `Store` 里已保留的回复（服务端只给未读数，不给总回复数）。MSC4306 只在服务端开启实验开关时可用，没开启就不能改话题订阅偏好。
- 拖拽式层级编辑器的候选只来自本地已加入房间（拖拽手势在自绘浮层里，不是系统级跨窗口拖放）；目录筛选面板的房间类型依赖服务端支持 `filter.room_types`，老服务端可能忽略该条件。
- 服务端全文检索依赖 homeserver 开启并索引 `/search`，且只覆盖明文房间；`order_by=rank` 等高级排序、`groupings` 分组和跨已离开房间的检索没有进 UI。本地搜索索引和本地历史加密都是设备本地能力，不跨设备同步。
- 设置文件加密是**设备本地的静态加密**：`settings.key` 与 `settings.json` 同目录、同权限，能防随手查看与只拷贝 `settings.json` 的备份，但能读该用户配置目录的进程也能读密钥；没有接系统钥匙串 / 硬件密钥，也不跨设备同步。
- Windows ARM64 目前编译不了：`github.com/kasuganosora/ui v0.4.7` 的 FreeType 结构体偏移量只有 `windows && amd64`（`font/freetype/offsets_windows_amd64.go`），换到 arm64 会报 `undefined: offFaceSize` 一类错误，需要上游库补对应 offsets。三平台 CI 矩阵因此只覆盖 Windows amd64。
- 演示模式的示例会话和自动回复只是为了看布局，不代表真实服务器行为。
