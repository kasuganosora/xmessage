# 协议与实现笔记

Matrix 协议覆盖清单、真 homeserver 上验证过的坑，以及各子系统的实现取舍。普通用户使用说明见 [README](../README.md)，构建与测试见 [开发文档](DEVELOPMENT.md)。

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


## 剩余边界

- 富文本排版仍不是完整 HTML 渲染器：没有多级列表缩进、列宽自适应表格或代码语法高亮；内联图片最多 3 张，且只有 WAV（8/16-bit PCM）能算出真实波形。
- 没有 push gateway 或移动端推送（本客户端只做桌面通知与服务端 push rules）；`coalesce` 动作和 MSC-level 条件扩展还没进编辑器。
- 话题浮层是 `/relations` 结果与本地折叠回复的合并；`ThreadCount` 只统计当前 `Store` 里已保留的回复（服务端只给未读数，不给总回复数）。MSC4306 只在服务端开启实验开关时可用，没开启就不能改话题订阅偏好。
- 拖拽式层级编辑器的候选只来自本地已加入房间（拖拽手势在自绘浮层里，不是系统级跨窗口拖放）；目录筛选面板的房间类型依赖服务端支持 `filter.room_types`，老服务端可能忽略该条件。
- 服务端全文检索依赖 homeserver 开启并索引 `/search`，且只覆盖明文房间；`order_by=rank` 等高级排序、`groupings` 分组和跨已离开房间的检索没有进 UI。本地搜索索引和本地历史加密都是设备本地能力，不跨设备同步。
- 设置文件加密是**设备本地的静态加密**：`settings.key` 与 `settings.json` 同目录、同权限，能防随手查看与只拷贝 `settings.json` 的备份，但能读该用户配置目录的进程也能读密钥；没有接系统钥匙串 / 硬件密钥，也不跨设备同步。
- Windows ARM64 目前编译不了：`github.com/kasuganosora/ui v0.4.10` 的 FreeType 结构体偏移量只有 `windows && amd64`（`font/freetype/offsets_windows_amd64.go`），换到 arm64 会报 `undefined: offFaceSize` 一类错误，需要上游库补对应 offsets。三平台 CI 矩阵因此只覆盖 Windows amd64。
- 演示模式的示例会话和自动回复只是为了看布局，不代表真实服务器行为。
