# Matrix Client

一个桌面版 Matrix 客户端，界面仿照 Telegram Desktop：左侧图标导航栏 + 会话列表，中间消息流，右侧会话详情与工具入口，默认使用深色主题。基于 [GoUI](https://github.com/kasuganosora/ui) 编写，支持 macOS、Linux、Windows。

![主界面：左侧会话列表、中间消息流、右侧会话详情](panel/testdata/screenshots/telegram_layout.png)

## 界面预览

| 截图 | 说明 |
| --- | --- |
| [主界面](panel/testdata/screenshots/telegram_layout.png) | 1280×800 三栏完整布局：搜索框与会话列表、带日期分隔和气泡的消息流、会话详情与置顶/通知开关 |
| [窄窗口](panel/testdata/screenshots/telegram_narrow.png) | 900×640 下右栏自动收起，会话列表和消息流保持可用 |
| [附件选择器](panel/testdata/screenshots/telegram_picker.png) | 点击输入框旁「＋」打开的只读文件选择浮层 |
| [SDF 字形](panel/testdata/screenshots/telegram_sdf.png) | 加 `-sdf` 后同一布局的字形效果 |
| [主菜单](panel/testdata/screenshots/telegram_menu.png) | 点击图标栏左上角汉堡按钮展开的侧边抽屉 |
| [会话资料](panel/testdata/screenshots/telegram_info.png) | 点击标题栏右侧「⋯」打开的资料卡 |
| [设置面板](panel/testdata/screenshots/telegram_settings.png) | 设置里的账号卡、开关分组与界面缩放 |
| [浅色主题](panel/testdata/screenshots/telegram_light.png) | 关闭夜间模式后的同一布局 |
| [头像与图片消息](panel/testdata/screenshots/telegram_avatar_image.png) | 真实 mxc 头像（圆形）与已发送图片的内嵌大图气泡 |
| [图片预览](panel/testdata/screenshots/telegram_image_viewer.png) | 点击图片消息打开的大图预览 |

截图是演示模式的 2 倍分辨率画面，数据为内置示例会话，不代表真实服务器内容。

<details>
<summary>展开窄窗口与文件选择器预览</summary>

![窄窗口自动收起右栏](panel/testdata/screenshots/telegram_narrow.png)

![文件选择器浮层](panel/testdata/screenshots/telegram_picker.png)

</details>

<details>
<summary>展开主菜单、会话资料与设置面板预览</summary>

![主菜单抽屉](panel/testdata/screenshots/telegram_menu.png)

![会话资料卡](panel/testdata/screenshots/telegram_info.png)

![设置面板](panel/testdata/screenshots/telegram_settings.png)

![头像与图片消息](panel/testdata/screenshots/telegram_avatar_image.png)

![图片预览](panel/testdata/screenshots/telegram_image_viewer.png)

</details>

## 下载与运行

每次推送都会在 GitHub Actions 里构建三个平台的可执行文件。打开仓库的 **Actions → 最近一次成功的 Build → Artifacts**，下载对应系统的压缩包即可。

| 系统 | 下载包 | 运行方式 |
| --- | --- | --- |
| macOS | `matrix-client-darwin`（或 `matrix-client-darwin-arm64` / `-amd64`） | 解压后执行 `./matrix-client` |
| Linux | `matrix-client-linux`（或 `matrix-client-linux-arm64` / `-amd64`） | 解压后执行 `./matrix-client` |
| Windows | `matrix-client-windows`（或 `matrix-client-windows-amd64`） | 解压后双击 `matrix-client.exe` |

不带架构后缀的包来自对应系统的原生构建；带后缀的包是交叉编译产物，功能相同。

运行前请留意：

- **Linux** 需要系统装好 `libfreetype6`（Debian/Ubuntu）或 `freetype`（Fedora），以及可用的 OpenGL / X11 桌面环境。
- **Windows** 解压时请让 `libfreetype.dll` 和 `matrix-client.exe` 留在同一目录，否则窗口打不开。包里已经带上。
- **macOS** 首次运行若被系统拦截，可在「系统设置 → 隐私与安全性」里允许打开。

## 快速上手

不填任何凭据直接启动，会进入**演示模式**：内置 6 段示例会话，输入框可以直接发消息并收到一条自动回复，用来熟悉界面，不需要服务器。

要连自己的 homeserver，用命令行启动：

```bash
# 密码登录（密码只用来换 token，不会保存）
matrix-client -homeserver https://example.org -user @me:example.org -password '你的密码'

# 或者直接用 access token
matrix-client -homeserver https://example.org -token '你的 token'
```

也可以直接在应用的登录界面里填写 homeserver、用户名、密码或 access token，并切换已保存的账号。只支持 SSO 的服务器会给出提示：浏览器完成认证后把 access token 填进来即可。

登录成功后下次直接启动就能接着用，不用再输凭据。退出登录用 `-logout`（会撤销服务端令牌并清掉本机会话与历史）。

常用参数：

| 参数 | 说明 |
| --- | --- |
| `-demo` | 强制进入离线演示模式 |
| `-homeserver` | homeserver 地址，没写 `https://` 会自动补 |
| `-user` / `-password` | 密码登录；密码不落盘 |
| `-token` | 直接用 access token，优先于密码 |
| `-logout` | 退出登录并清除本机会话与历史 |
| `-account` | 使用已保存的某个账号 |
| `-list-accounts` | 列出已保存的账号后退出 |
| `-backend` | 渲染后端：`auto`（默认）/ `metal` / `vulkan` / `gl` |
| `-sdf` | 使用 SDF 字形图集（默认灰度覆盖率图集） |
| `-width` / `-height` | 窗口大小，默认 1280×800 |
| `-no-e2ee` | 关闭端到端加密，仅用于排查问题 |

快捷键：

| 快捷键 | 作用 |
| --- | --- |
| `Ctrl+F` | 搜索消息 |
| `Ctrl+K` | 房间工具 |
| `Ctrl+,` | 设置 |
| `Ctrl+Shift+V` | 从剪贴板读文件路径并发送附件 |
| `Esc` | 关闭当前浮层 |

左侧图标栏可以切换会话、搜索、房间、账号和设置；左上角的汉堡按钮展开主菜单，里面有夜间模式开关。标题栏右侧依次是搜索、右栏开关和会话资料卡。

从源码构建需要 Go 1.26+：

```bash
git clone git@github.com:kasuganosora/xmessage.git
cd xmessage
make run
```

`make build` 生成可执行文件，`make cross` 一次编出各平台产物到 `dist/`。

## 能做什么

**聊天**
- 消息发送与乐观回显、失败标红、输入状态、Markdown 格式（粗体/斜体/代码/链接/引用/列表/表格/代码块）、富文本与可点击链接
- 回复、编辑、撤回、表情回应、置顶、已读成员、编辑历史、举报、载入附近消息，都在消息右键菜单里
- 图片/视频/音频/文件收发，缩略图、大图预览、保存到下载目录、上传进度与单独取消
- macOS 可把 Finder 里的文件直接拖进窗口发送；其它平台用文件选择器或粘贴路径
- 音视频可用系统播放器播放，或在应用内播放器里播放/暂停/停止并查看进度
- 话题（thread）浮层、话题回复、话题未读数与通知偏好
- 本地消息搜索与服务端全文检索，搜索结果可跳回原消息

**房间与联系人**
- 创建房间/加密房间/公开群/空间、发起私聊、加入房间或别名、申请加入、浏览公开房间目录并筛选
- 邀请成员、成员列表与资料、权限设置、移出/封禁、待处理邀请、接受/拒绝邀请
- 房间名/主题/头像、置顶消息、加入方式、历史可见范围、别名、空间层级（含拖拽式编辑器）、房间升级、离开房间

**账号与加密**
- 图形登录界面、多账号切换、端到端加密（Olm/Megolm）、设备信任状态、SAS/emoji 验证
- 交叉签名、恢复密钥与密钥种子导入导出、密钥备份与恢复

**个性化**
- 浅色/深色主题、字号、桌面通知与通知预览、typing、自动已读、缩略图自动下载、SDF 字形
- 服务端通知规则编辑、本地历史加密、设置文件加密、本地搜索索引、重置设置
- 右栏可收起，窄窗口自动收起；底部状态栏显示连接状态

## 数据保存在哪

登录信息、加密密钥、本地消息历史、设置都放在系统配置目录下的 `matrix-client/` 里，每个账号各自独立。密码不会保存；会话与密钥按仅本人可读的方式保存，重启后可继续解密历史消息。设置里可以额外打开本地历史加密与设置文件加密（设备本地的静态加密，不跨设备同步）。`-logout` 会清掉本机会话与历史。

## 已知限制

- 富文本不是完整 HTML 渲染器：没有多级列表缩进、自适应列宽表格或代码语法高亮。
- 没有移动端推送；服务端全文检索需要 homeserver 开启 `/search`，且只覆盖明文房间（加密房间用本地搜索）。
- 话题订阅偏好、房间类型筛选等少数功能依赖服务端支持相应实验能力，不支持时会明确提示。
- Windows 目前只提供 amd64 版本，暂不支持 ARM64。
- 演示模式的示例会话和自动回复只是用来看布局，不代表真实服务器行为。

完整边界说明见 [协议与实现笔记](docs/PROTOCOL.md)。

## 更多文档

- [开发文档](docs/DEVELOPMENT.md)：从源码构建、测试、目录结构、跨平台构建与 CI、真实 homeserver 联调
- [协议与实现笔记](docs/PROTOCOL.md)：Matrix 协议覆盖清单、协议细节与实现取舍
