# 架构

[English](../en/architecture.md) | [简体中文](architecture.md)

serialtap 是一个 Linux / macOS / Windows 三平台守护进程，把"一台主机上插着
一堆 USB 串口板"变成"一个目录下持续采集、带时间戳、可轮转的日志" —— 并且
从不与其他工具抢串口。本文说明它是怎么建的，更重要的是那些麻烦的地方
*为什么*长这样。

## 包结构

依赖单向，自编排层向下：

```
main.go                    薄入口：os.Exit(cli.Run(...))
   │
internal/cli/              子命令分发、flag 解析、命令编排
   ├── internal/config/        配置结构体 + JSON 加载
   ├── internal/device/        设备发现 + 稳定身份（Linux sysfs by-path / Windows 注册表 / macOS ioreg）
   ├── internal/daemon/        热插拔循环：枚举 diff、起停采集器、release/flash/reopen/reset 编排
   │     ├── internal/collector/   每设备一协程：open-once-and-hold、行拼装、挂起/恢复/手动重开
   │     ├── internal/logstore/    双通道文件、轮转、保留期清理
   │     ├── internal/signature/   错误签名引擎
   │     ├── internal/flash/       esptool 命令构建/执行、flasher_args.json 解析
   │     └── internal/pause/       PAUSED 文件 + 模式状态
   ├── internal/ctl/           控制 socket 服务端/客户端（JSON 行；Windows 走 AF_UNIX）
    ├── internal/authority/     最高权限节点身份与签名策略（Ed25519 公钥 pin、单调 epoch、规范 JSON）
   ├── internal/web/           观测与操作面板（SSE 实时尾随、刷机上传、命令转发）
   │     └── internal/mesh/    选配 LAN mesh：UDP beacon 发现 + PSK 加密信道；远端 peer 是同一 handler 的第三个前端（上传/尾随桥接/代理隧道）
   ├── internal/tray/          托盘/菜单栏（darwin+cgo 内嵌于 run；Windows systray 进程；其余平台桩）
   ├── internal/analyze/       离线：签名汇总 + addr2line 解码
   ├── internal/logquery/      只读日志检索（文件发现、尾部读取、正则搜索）
   └── internal/agent/         stdio MCP 服务（JSON-RPC 2.0）：给 AI agent 的只读工具

internal/testutil/          跨包测试助手（假串口、等待/读文件等）
```

## 数据流（守护模式）

```
每 poll_interval_ms:
  Enumerate()                       ← /dev/serial/by-{id,path} + sysfs VID:PID
    与在线采集器按 by-path key 求 diff
      新 key     → 建 DeviceWriter + 采集器协程
      消失的 key → 停采集器、释放设备名
  PAUSED 文件 mtime 变化则热重载
  处理 release 到期（限时/空闲检测）

采集器协程（每设备一个）:
  open 端口（仅一次）→ 释放 DTR/RTS → 读循环
    以 '\n' 结束的行 → WriteLine 进全量通道 + 签名匹配
    签名命中          → WriteEvent 进事件通道
  出错/暂停/挂起时：落盘半行、关端口、退避、重试
```

## 稳定身份：物理口，而不是 by-id 或 tty 名

tty 编号按枚举顺序分配 —— 设备重插或邻居消失都会变。by-id 只有在适配器
有序列号时才稳定：两只同型号 CH340 的 by-id 字节级相同，光靠 by-id 分不出
同型号的两块板。

因此 serialtap 以**物理 USB 口**作为设备 key，三平台各有一条发现路径：

| 平台 | key 来源 | by-id 形态 |
|---|---|---|
| Linux | sysfs `/dev/serial/by-path` | `usb-Espressif_USB_JTAG_...` |
| Windows | 注册表 USB 实例 ID（复合设备走 `&MI_00` 接口子键下的 PortName） | `USB\VID_303A&PID_1001\...` 实例路径（内嵌 MAC） |
| macOS | `ioreg` 解析 USB `locationID` | `usb-<vid>_<pid>[-<序列号>]`（风格与 Linux 对齐） |

设备身份在重枚举后不变，插在不同口的两只同型号适配器是两个不同的 key。
by-id 仍作*展示/命名*身份（人类可读，可能内嵌序列号/MAC），配置 `names`
规则因此可跨平台复用。Linux 上设备发现要求 by-path 条目存在，这同时滤掉了
非 USB 串口（主板 `ttyS*`）；Windows 只认注册表里的 USB 串口；macOS 只枚举
`/dev/cu.usb*`。

Linux 的 VID:PID 从 sysfs 读取：从 `/sys/class/tty/<tty>/device` 向上最多
走 4 层，找到含 `idVendor`/`idProduct` 的目录。

## 复位语义（open-once-and-hold）

**open 或 close USB 串口设备都会给板子的复位线一拍脉冲。** 适配器芯片
（CH340/CH343…）的驱动在 open 时断言复位线；ESP32-S3 原生 USB_SERIAL_JTAG
外设在硅内实现了同样的自动复位语义（实测：open 后 3ms 出现
`rst:0x15 (USB_UART_CHIP_RESET)`，close 后设备重启）。这是宿主侧 CDC 握手
行为，用户态拦不住（pyserial 的 `rts=False/dtr=False` 也没用）。

采集器把这些结论代码化：

1. **每物理设备恰好 open 一次并长期持有。** 绝不周期性重开。热插拔接入时
   设备刚上电，这一拍无感；刷机前 `pause` 会复位板子 —— esptool 本来就要
   复位，无妨。
2. **open 后立即释放 DTR/RTS。** CH340 接线的板上 RTS 接 EN；不释放的话板子
   被按在复位态，0 字节输入。其他板无副作用。
3. **静默看门狗默认关。** fd 挂死的一种形态是 `read` 永远返回 0 且不报错；
   看门狗在静默 N 秒后强制重开能救回来 —— 但它也会每 N 秒把合法安静的板子
   复位一次。所以 `silent_reopen_s = 0`，除非你确定设备有周期输出
   （如 30s 心跳）。
4. **读错误立即放弃 fd。** USB 重新枚举表现为读错误；恋战死 fd 会错过设备
   重启 —— 最贵的一类诊断数据丢失。重连按指数退避（`reopen_min_s` 翻倍到
   `reopen_max_s`）；任何成功 open 过的会话结束后退避复位，一次偶发断连
   不会把退避棘轮到上限。

## 零丢失行拼装

串口数据按任意分块到达，不看行边界。采集器的行拼装器把尾部缓冲跨读取保留，
只在 `\n` 到达时吐出一行（剥掉 `\r`）。端口关闭时若还有半行未结束，尾部以
`…partial` 前缀落盘，绝不静默丢弃。连续 64 KiB 无换行的异常流会整块作为
一行吐出，而不是无界缓冲。

## 双通道日志、轮转、保留期

每设备在 `<root>/<name>/` 下：

- `serial-YYYYMMDD.log` —— 全量，每行前缀 `[YYYY-MM-DD HH:MM:SS.mmm]`
- `events-YYYYMMDD.log` —— 签名命中（`[签名] 前 200 字符`）+ 采集器生命
  周期事件（`[collector <name>] …`）

轮转：日期变更开新文件对；超过 `rotate_max_mb` 加 `.001`、`.002`… 后缀
（两个通道都有）。守护进程重启后，续写当日既有文件，且后缀计数从既有最大
编号续起，重启绝不与早先的轮转撞车。保留期清扫（启动 + 每小时）按 mtime
删除早于 `retention_days` 的 `*.log`。

## pause / release / flash 编排

三层"不采集"状态，都为了让外部工具能安全用口：

1. **PAUSED 文件**（`<root>/PAUSED`，每行一个正则）。模式级、跨重启持久、
   mtime 变化热重载。采集器关闭串口并轮询等待，直到模式移除。
2. **release**（采集器上的 `Suspend`/`Resume`）。程序化、按设备、经控制
   socket。`Suspend` 直到端口*真正关闭*（或超时）才返回，调用方即可独占
   打开。回采要么限时（`--for`），要么空闲触发：守护进程扫描 `/proc/*/fd`
   找该 tty 的其他持有者，连续 3 秒无人持有即恢复 —— 扫描只读符号链接、
   绝不碰端口本身，探测动作不会发出复位脉冲。
3. **flash** —— 守护进程对每台命中设备串起上述原语，逐台执行：
   `Suspend`（10 秒预算）→ 标记 `flashing` → 运行 esptool（其 stdout 与
   stderr 经控制 socket 流式回传；`\r` 也算行界，进度条能透过来）→
   `Resume`。esptool 失败时采集器同样恢复；客户端失败自动重试（默认
   3 次 × 5s，吸收 Windows CDC 复位后首开瞬时失败）。正则匹配多台时
   **默认拒绝并列出设备名**（防误刷在测设备），`--all` 才逐台执行。

`resume`（控制命令）一次清掉匹配的 PAUSED 条目*并*撤销未到期的 release。

## proxy / reopen / reset：透传与两层自愈

- **proxy（透明透传）**：挂起独占（不关采集逻辑）→ 为设备建 127.0.0.1
  TCP 端点双向转发 → 期间采集照常（tap 模式双向落全量日志，可按行正则
  剔除高频遥测）。端点所有权语义：owner 停止时 sharer 会话保留所需状态；
  设备拔出/守护退出自动收口。
- **reopen（串口层自愈）**：立即关口 → 采集循环读错误退出 → **跳过退避**
  立即重开。手动例外路径（见复位语义），多台门禁同 flash。
- **reset（USB 层自愈，仅 Windows）**：让口 → `pnputil /restart-device`
  重启设备串口接口节点（等效软件拔插）→ 用自身枚举器确认重枚举 → 回采。
  需管理员：非提权守护进程自动弹 UAC 重试；pnputil 失败时退出码可能仍
  为 0（实测 Win11），成败判定用输出标记 + 枚举复核，不信任 exit code。

## Web 面板

`internal/web` 与 ctl 走**同一条处理路径**：面板按钮 → `/api/cmd`（白名单
与 ctl 同源）→ daemon 方法，不引入第二套控制逻辑。观测侧用 SSE 尾随
日志（增量推送、自动跟随轮转）；刷机走专用 `/api/flash` 上传端点
（多镜像+偏移或 flasher_args.json → 落盘 `root/.flash-upload/` → 复用
daemon 编排 → esptool 输出 SSE 实时回放 + 历史回放）。面板只监听本机
回环，与 ctl socket 同信任域；`web_addr` 可把面板暴露到 LAN——这会用便利
换信任边界，面板无认证，只适用于可信网络（非回环绑定时守护启动告警）；
**不做任何业务逻辑**。

## 多 PC mesh（选配）

`internal/mesh` 把同一局域网里的 N 个 serialtap 实例变成一个管理面。设计
规则与 Web 面板同源：**不引入第二套控制逻辑**——远端 peer 只是同一
handler 闭包的第三个前端，因此每条命令（含流式的 flash-log 逐行回传）
本地/远端行为完全一致。

- **发现**：每个节点每 `mesh_announce_s` 秒向所有非回环网卡的定向广播
  地址发一个小 UDP 包（`serialtap-mesh {v,id,name,port,fp}`）。`fp` 是
  密钥对节点 id 的 HMAC 指纹——同密钥实例互认，不同密钥实例静默互不可
  见，密钥本身永不上网。连续 3 个间隔未见的 peer 过期摘除。静态种子
  （`mesh_peers`）补充显式 `host:port`（AP 隔离/跨网段用），首次握手
  成功后学到节点身份。
- **信道**：客户端拨 peer 的 TCP 端口，双方按连接派生密钥——明文 hello
  帧带随机 salt，HKDF(主钥, salt, "c2s"/"s2c") 得到每方向一把
  AES-256-GCM 钥（防反射）。主钥 = PBKDF2-SHA256(口令, 600k)，进程启动
  时派生一次。**能解开帧即完成认证**——没有可钓鱼的独立握手 token。每帧
  以（帧类型 + 方向内递增计数）作 AAD 密封，重放/乱序帧即拒；握手自报带
  时间戳（±10 分钟容差）与自报监听端口（对端 beacon 还没到也能先登记）。
- **为什么加密而不是裸 token**：这条信道上会走刷机镜像、esptool 输出和
  NVS 提取内容（可能含真实凭据）。
- **帧类型**（长度前缀 + 1 字节类型 + 载荷）：`req/resp`（ctl
  Request/Response 信封，流式命令以 `end` 帧收尾）、`up/upAck`（1MB 分块
  上传——ack 携带服务端落盘绝对路径，发起侧据此改写 flash spec 到对端
  真实存在的路径）、`down/block`（产物下载）、`tail`（日志尾随，与面板
  同一套最新文件 + 大小差分 + 轮转跟随逻辑）、`dial/ack/wire`（代理裸
  字节隧道——`dial` 之后连接切换为双向不透明 `wire` 帧）。
- **远程刷机**：发起机可读的镜像分块上传到 peer 的
  `<root>/.flash-upload/mesh-<sid>/`，spec 改写为那些路径后在对端走普通
  flash 编排。`--args-file` 在本地解析、逐 bin 上传、chip 提示随迁。
- **远程 dump**：发起侧把 `OutPath` 置空，peer 写进自己的
  `<root>/.mesh-share/` 并随 `end` 帧返回一次性 token；发起侧凭 token
  下载并写用户指定的本机路径。**token 只指向 peer 自己产出的文件**——
  mesh 成员不能读任意文件；token 用一次即废。
- **代理隧道**：`proxy --peer` / `mesh forward` 拨通 peer，对端对匹配设备
  ProxyStart 并把回环端点桥进加密信道；发起侧得到本地
  `127.0.0.1:<随机>` 监听。`at --peer` 就是它 + 常规控制台注入，CLI 代码
  除旗标外零改动。
- **审计纪律**：mesh 日志只记命令名、peer 身份与字节数——帧体（可能含
  NVS 值）永不落日志，与 `daemon/board.go` 同规。
- **自动链接与配对（第二道门）**：节点对发现的每个 peer 自动拨链并保活
  （配对帧 + ping 心跳 + 读侧活性探针 + 指数重连退避）。任何持钥来话都是
  一次*敲门*：peer 进待授权名单，操作帧一律拒绝并附上要跑的
  `mesh approve` 命令，直到 owner 批准（`mesh pair` / `mesh approve` /
  面板 ✓✗）。授权表在 `<root>/.mesh-peers.json`（approved/pending/revoked），
  重启不丢；撤销立即掐断该 peer 的活动连接、即时生效。
  `mesh_auto_approve: true` 收回"持钥即信任"模型。`mesh status` 的
  auth/peer_authed 字段展示双向授权态（互相批准显示"双向✓"）。
- **最高权限节点（authority）**：全网 pin 一个 Ed25519 公钥（`mesh_authority_pubkey`，单值字段），私钥只在 authority 节点（`mesh_authority_key_file`）。authority 签名的策略（单调 epoch）可批准/撤销**任意节点之间**的配对；策略帧在配对闸门之前处理，因此能引导尚未配对的节点，但授权来源是签名而非发送者身份。节点只执行 approver 为自己的动作，旧 epoch 拒绝并持久化已见最大值。authority 不改变 `mesh_access` 的 ro/rw 判定。一次性配对码（`mesh code`/`mesh claim`）用 8 位短码完成双向批准：短时、单次、限次，信道仍由 PSK 加密。
- **默认关闭**：`mesh_enabled=false` 时不开任何端口，回环-only 姿态不变。
  CLI 永不持有密钥——`--peer` 只是请求上的一个字段，转发由本地守护完成。

## 控制 socket

unix 流式 socket（Windows 走 AF_UNIX，Win10 1803+），双向每行一个 JSON
对象；见[控制协议](control-protocol.md)。socket 权限 0600 —— 仅同用户。
默认路径三平台不同（Linux `$XDG_RUNTIME_DIR` → `/tmp` 回退；Windows
`%LOCALAPPDATA%\serialtap\serialtap.sock`）。有活实例持有 socket 时第二个
`serialtap run` 拒绝启动；崩溃残留的死文件自动清理。

## 测试策略

- **端口 seam**：`collector.OpenPort` 是包级变量；测试换成
  `testutil.FakePort`（脚本化的数据块、close/DTR/RTS 跟踪），整条
  读取→拼装→写盘→签名链路离线跑通，无需硬件。
- **注入边界**：守护进程的枚举函数与日志器是构造参数 —— 测试喂合成的设备
  清单；logstore 测试在临时目录上覆盖轮转与保留期。
- **模糊测试**：行拼装器与 Backtrace 地址解析器有 fuzz 目标。
- **端到端**：socat PTY 对在 Linux 上让真实采集器跑真实（虚拟）串口。
- CI 门禁：golangci-lint、`go test -race`、80% 覆盖率。

## 平台支持

三平台全功能一等公民：设备发现各走原生来源（Linux sysfs / Windows 注册表 /
macOS ioreg），控制通道统一 unix socket（Windows 为 AF_UNIX，Win10 1803+）。
平台差异集中在少数能力上（详见 README 的平台支持表）：

- `reset`（USB 层软重枚举）仅 Windows —— 依赖 `pnputil` 重启设备节点
- release 的空闲自动回采依赖端口持有者检测（Linux `/proc/*/fd`、macOS
  `lsof`）；Windows 无对应机制，用 `--for` 限时回采或 `resume` 手动回采
- 托盘形态不同：macOS `run` 内嵌菜单栏（darwin+cgo）；Windows 用独立的
  `serialtap tray` 进程；Linux 无 GUI 桩，用 Web 面板
- 发布产物（`v*` 标签触发 CI）：Linux tar.gz（amd64/arm64）、macOS
  universal .app+DMG、Windows Inno 安装包 + 便携 zip

Windows 侧的工程结论（实测沉淀）：AF_UNIX 上 `conn.Close()` 不中止在途
`Read`、对已关监听的 `connect()` 会永久阻塞 —— ctl 服务端 Close 需要
主动断开已接受连接 + 限时兜底；CDC 设备复位后首次 open/SetCommState
常瞬时失败 —— flash 客户端带重试吸收。

## 设备身份画像（facts）

`internal/facts` 把"这块板是谁/什么状态"做成自动积累的旁路产物，**不占用
采集主路径**：collector 每喂一行日志，facts 同步喂一次（纯内存匹配，无 IO）。

- **三级来源与优先级**：`#DEV` 固件自述（origin=dev，最高）> esptool 深度
  识别探测（probe）> 被动日志规则（log，最低）。低优先级来源不覆盖高优先
  级已确立的事实；同来源新值可覆盖（IP/信道会漂移）。
- **被动规则**用真机日志行校准（复位 banner→复位原因、esp_psram 行→
  PSRAM、wifi 行→信道/IP/SSID），每条事实带证据行与时间戳——面板详情表
  可回溯"这个结论是从哪行日志来的"。
- **深度识别**：面板身份弹窗一键触发 esptool `flash_id` 探测（会复位板子，
  有确认提示），芯片修订/MAC/flash 容量/器件 ID 回填为 probe 事实。
- **持久化**：`<root>/<dev>/info.json`，守护重启/换名继承后从日志末尾回灌
  256KB 秒级恢复身份；摘要字段（model/chip/flash/psram…）随 status 与
  mesh 聚合全网广播。
- **边界**：`#DEV` 键空间封顶 32、值截断 256——固件侧异常输出不能撑爆
  info.json；SSID/IP 在面板展示侧默认掩码。

## 托盘与守护生命周期（Windows）

托盘（`internal/tray`）是**纯 ctl 客户端**：不碰串口、不落日志，与守护只经
控制 socket 通信——托盘崩溃/退出对采集零影响。

- **单实例守卫**：命名互斥体 `Local\serialtap-tray-singleton`——快捷方式/
  双击可被反复触发，第二实例提示后即退，不堆图标。
- **启动即探活自动拉起**：ctl socket 发一条 status（一问一答；楔死——
  连上但不应答——视作未运行），未运行则后台无窗口 spawn
  `serialtap run`；子进程输出落 `<root>/tray-spawn.log`（无窗口进程的
  唯一诊断面）。仅启动时拉起一次：运行中守护退出不自动重拉，与
  「退出托盘不影响守护」对称。
- **无参数入口**：Windows 上裸跑 `serialtap.exe` = 进托盘（= 双击即用）；
  `-h` 照旧输出全部命令；非 Windows 平台维持打印用法。
- **采集优先降级**：mesh 端口被同机其他实例占用时 `run` 不再致命退出——
  本实例 mesh 关闭并记日志，串口采集照常（托盘拉起的子守护在端口冲突
  场景下此前会秒死）。
- macOS 是另一种形态：`run` 默认内嵌菜单栏托盘（同进程，CGO），行为见
  平台支持一节。

## 安全模型总览

信任域从内到外三层，每层独立设防：

1. **ctl socket（本机同用户）**：unix socket 0600（Windows AF_UNIX 无权限
   语义，本机任意进程可连——文档明示边界）；有活实例持锁时拒绝第二实例。
2. **Web 面板（回环）**：默认只听 127.0.0.1。`apiGuard` 中间件——回环绑定
   时 Host 白名单（防 DNS rebinding）；任意绑定时仍拦非回环 Origin；
   `/api/flash` 额外要求 `X-serialtap: 1` 自定义头（multipart 是
   CORS-simple 内容类型，表单可免预检直刷）。面板 HTML/JS 无外部依赖、
   单文件内嵌，模板插值经静态门禁（XSS）。`panel-rev` 指纹随 status 下发，
   守护升级后旧页面 1s 内自愈刷新。
3. **mesh（LAN）**：PSK 派生每连接双向密钥（AES-256-GCM + 帧序 AAD 防重放
   + salt 查重防会话重放）；持钥是第一道门，**节点自报 ID + 全员共享口令
   意味着持钥者可冒充已批准 ID**——第二道门（approve/pending/revoked）
   防误连不防内鬼；`mesh_access: ro` 在入站咽喉拒绝一切写命令与数据隧道
   （含上传）。敏感产物（NVS dump/刷机镜像/下载 token）全生命周期回收：
   用后即删 + TTL + 启动清扫。`0.0.0.0` 面板与 `mesh_auto_approve` 都是
   明知权衡，文档与启动告警同步提示。
   authority 私钥是全网最高信任凭据：持有者可修改任意配对，必须按最高敏感级别保护；每个节点只 pin 一个 authority，pin 不同的节点属于不同信任域。

**日志纪律**：mesh 帧体（可能含 NVS 凭据）、密钥、密钥指纹之外的口令
信息永不落日志；设备日志属本地数据（不入仓），仓库侧文档截图一律脱敏。
