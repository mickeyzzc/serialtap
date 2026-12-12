# Changelog

## Unreleased

- feat(mesh): **最高权限节点（authority）**——全网 pin 一个 Ed25519 公钥
  （`mesh_authority_pubkey`，单值字段；私钥只在 authority 节点
  `mesh_authority_key_file`）。authority 签名的策略带单调 `epoch`，可批准/
  撤销**任意节点之间**的配对；策略帧先于配对闸门处理（能引导未配对节点），
  节点验签后只执行涉及自己的动作，旧 epoch 拒绝并持久化。新增
  `mesh authority init|status|grant|revoke|push|export|apply`。
- feat(mesh): **Web 配对中心**——面板新增 mesh 视图：节点矩阵（双向授权、
  接入级别、延迟）、待授权队列（批准时选取 ro/rw）、authority 策略控制台
  （仅 authority 节点）、一次性配对码生成/认领。
- feat(mesh): **一次性配对码**——`mesh code` / `mesh claim`：8 位码、
  5 分钟、单次、限 5 次尝试，两台机器各操作一次即双向批准；信道仍由
  `mesh_key` 加密。
- feat(mesh): **按 peer 的接入级别**——配对条目可单独设 `ro`/`rw`
  （`mesh approve <id> --access ro`），节点级 `mesh_access` 仍是上限；
  入站请求/上传/隧道都按该 peer 的实际级别判定。
- feat(mesh): **最小权限默认**——新批准 peer 默认只读（`mesh_new_peer_access: ro`），
  `mesh_auto_approve` 的授予级别可用 `mesh_auto_approve_access` 单独收窄；显式
  `--access rw` 才放开写权限，已有 peer 无参重批不降级。
- feat(web): `mesh-admin` 控制命令返回配对表、authority 状态与本机身份；
  `peer_authed_known` 区分“对端未批准”与“未知”。

## 0.3.0 - 2026-12-09

- feat(web): **交互重构——总览/问题中心、设备管理与批量调试、单体详情、使用引导**。
  导航改为 总览 | 设备 | 日志 | 波形，默认落在总览（先发现问题再干活）：
  **问题中心**聚合守护不可达、设备静默 >5min、重开 ≥3、采集暂停/串口让出、
  从未收到数据、mesh 节点离线、待授权配对与近 30min 崩溃/错误事件，每条带
  严重度、证据行（设备/端口/时长/原始报错）与一键动作（看日志、软重连、恢复、
  批准配对、跳到现场），「待处理问题」KPI 只数严重+注意；**设备页**为可搜索/
  状态筛选的设备表（本地+mesh 远端），勾选出现批量栏（批量刷机、暂停/恢复、
  软重连、让口、代理、USB 重置、导出日志），点行打开单体调试详情（身份事实、
  实时日志尾巴、全套单机动作）取代旧设备身份弹窗；**批量刷机**按所属节点分组
  逐组刷写并支持 all=true 刷该节点全部；**使用引导**首访自动弹出、实时勾选四步
  状态、可随时从「指南」重开；帮助按新 IA 重写；排版统一字号阶梯与 8px 间距。
  顺带修复 events/help 模块在拆模块后未被入口导入（事件时间线曾失效）。

- feat(proxy): **网络串口桥（#93）**——`serialtap proxy RE` 新增
  `--listen ADDR` 与 `--token T`：端点从硬编码 `127.0.0.1:0` 变为可配
  监听地址（如 `:7788` 对局域网开放），远程主机拨此端点即可读写本地
  串口；`--token` 启用接入握手——客户端 5s 内先发送一行令牌（恒定时间
  比较，绝不入日志），首行之后的余量字节原样入桥（业务首包不丢）。
  端点所有权/单客户端/tap 剔除/断线摘除语义全部不变；`--peer` mesh
  隧道路径不受影响（与 `--listen/--token` 互斥，防呆报错）。TCP 流
  不加密，跨不可信网络请走 mesh。见 `docs/{en,zh-CN}/cli-reference.md`。
- feat(sink): **Prometheus 指标导出（#92）**——`sinks` 新增 `prometheus`
  后端：拉模式（`listen` 本机起 `/metrics` 端点供抓取）或推模式（`url`
  指向 Pushgateway，按批 POST 累计快照）。指标为计数器
  `serialtap_lines_total` / `serialtap_bytes_total`（`device`×`channel` +
  静态 `labels`），不含行内容——行内容外发用其它后端。复用 sink worker
  有界队列/批量骨架：拉模式 Send 纯原子累加，采集零阻塞；worker 停止
  时经 `io.Closer` 关停监听。纯 Go 零新依赖。配置与指标说明见
  `docs/{en,zh-CN}/log-sinks.md`。
- redesign(web): **面板 UI 全面重做**——新设计系统（更大的字号阶梯、间距节奏、
  更高对比度与统一圆角/阴影）、头部状态与操作分组、工具条分隔与图标化搜索、
  窗格/卡片/KPI/波形/弹窗统一视觉语言、移动端 375px 无横向溢出。功能、
  元素 id、`data-a` 契约与 i18n 词典完全不变（交互回归全绿）。
- feat(fleet): **全网热配置**——`serialtap fleet status|set|push|clear`：一处配置
  经 mesh 同步到所有节点并即时生效，覆盖 `sinks`（日志外发）、
  `signatures_extra`、`proxy_tap_exclude`、`exclude`、`names`。覆盖文档存
  `<root>/.fleet-config.json`（0600；启动加载且优先于 config.json）。
  守护侧原子热切换：sink 队列冲刷、签名引擎重建、在跑采集器更新、枚举规则
  即时生效，全程不重开串口。`push` 逐节点转发并汇总结果（ro 节点拒写，
  旧版本明确报不支持，不假装成功）。
- feat(sink): **日志外发到中心日志系统**——`sinks` 配置数组把每一行/事件
  异步镜像到 Loki、VictoriaLogs、Elasticsearch/OpenSearch、Graylog(GELF)、
  Splunk HEC、OTLP/HTTP、Syslog(RFC5424)、Datadog（纯 Go，无新依赖）。
  每目标独立 worker：有界队列（满则丢弃并计数）、批量聚合、指数退避重试，
  采集永不阻塞；守护退出时冲刷队列。`logstore.DeviceWriter.SetTap` 是唯一
  接入点（覆盖代理透传/半行落盘等全部写路径）。配置与后端示例见
  `docs/{en,zh-CN}/log-sinks.md`。
- feat(cli/agent): **AI agent 接入**——`serialtap mcp` 以 stdio MCP 服务
  暴露只读调研工具（设备/守护/mesh 状态、日志清单、尾部读取、正则检索、
  错误签名汇总、Backtrace 解码；tail/search 可选 serial/events 通道；
  协议层手写 JSON-RPC 2.0，无新依赖）；新增
  `serialtap logs [RE]` 日志只读检索命令
  （`--lines/--grep/--kind/--files/--json`）与 `list`/`status --json`；
  `integrations/skills/serialtap.md` 提供 agent skill，双语接入指南见
  `docs/{en,zh-CN}/ai-agents.md`。
- docs: **文档体系重构**——截图目录标准化为 `docs/images/panel-*.png` 并
  新增设备身份/配置速览/mesh 三张（共 7 张，DOM 级脱敏：用户名/节点名/
  SSID/内网段/MAC 全替换）；新增**用户教程**（`docs/{en,zh-CN}/tutorial.md`：
  五分钟上手→面板导览→日常操作→身份体检→mesh 组网→问题速查）；**架构
  文档扩充**三节（设备身份画像 facts / 托盘与守护生命周期 / 安全模型
  总览，双语）；README 文档节去重（Control protocol 此前列了两次）并接
  入教程；清理 docs 根层三个"已迁移"占位文件。

- fix(mesh): **自动端口成对绑定抗 UDP 排除段**——TCP `:0` 临时分配的端口在
  Windows 上可能落在系统 UDP 排除段（Hyper-V/WSL 保留区间），同端口绑
  beacon UDP 报 WSAEACCES（2026-10-22 CI windows runner 挂掉的
  TestNodeUDPDiscoveryPair 即此因）。改为自动端口时先 UDP `:0` 探测——
  UDP 分配器给出的端口天然避开排除段——再 TCP/UDP 显式绑同号，探测竞态
  换端口重试兜底；固定端口与 NoUDP 路径行为不变。

## v0.2.1 (2026-10-20)

- fix(tray/cli): **Windows 托盘三连修（双击/多开"程序没起来"的完整闭环，#83）**：
  1. **托盘单实例守卫**（命名互斥体）——安装包快捷方式/双击反复触发时不再
     堆叠多枚托盘图标，后开实例提示"托盘已在运行"即退；
  2. **启动托盘即自动拉起守护进程**（ctl socket 探活 + 后台无窗口 spawn）——
     此前守护未运行只显示"未运行"等用户手点菜单「启动守护进程」，双击/
     快捷方式打开后"图标有了、程序没起来"即是此因；仅启动时拉起一次，
     运行中守护退出不自动重拉（保持"退出托盘不影响守护"的对称语义）；
  3. **无参数双击 = 进托盘**（此前只打印用法即退，窗口一闪而过）——
     Windows 上双击 `serialtap.exe` 即 托盘 + 自动守护，portable 包开箱
     即用；`-h/--help` 照旧可看全部命令，非 Windows 平台维持打印用法。
  4. 配套：mesh 端口被占不再杀死守护进程（采集优先，本实例 mesh 降级
     关闭并记日志——托盘拉起的子守护在端口冲突时此前会秒死）；托盘拉起
     的守护子进程输出落 `<root>/tray-spawn.log`（无窗口进程此前完全无
     诊断）。

## v0.2.0 (2026-10-19)

- **fix: 发版前全面评审修复批（21 项，#52–#72）**——四模块并行修复（daemon
  编排 / web 安全 / mesh / cli-config 工具链），全部带回归测试，多数先红后绿：
  - **daemon 核心**：collectors map 并发读写 fatal 崩溃（面板轮询叠加热插拔
    即触发、崩溃丢全部在采日志——加 RWMutex + 并发 -race 测试）；Suspend
    超时回滚（此前采集器永久悬挂、resume 无效）；ctl 响应写超时 + 死连接
    标记（慢客户端不再永久楔死 opMu）；Windows 超时杀整棵 esptool 进程树
    （.bat 残壳孙进程持口）；带会话拔板泄漏（移除路径补 DetachProxy）；
    logstore Close 后拒绝重开（fd 泄漏）；枚举瞬时失败不再全员拆采集器
    （跳过 diff + 连续 3 拍 miss 去抖 + 快换收口）；落盘失败/恢复事件化。
  - **web 安全**：面板存储型 XSS 收口（设备自报 facts 未转义进
    innerHTML/title——恶意固件可横向刷全部在接设备；esc() 补引号转义 +
    模板插值静态门禁）；/api/flash CSRF（multipart 免预检表单直刷）与
    DNS rebinding（全 API Host/Origin 校验 + X-serialtap 自定义头）；
    mesh 尾随 SSE 并发写 ResponseWriter 竞态；flashStream 快照+订阅
    原子化（done 事件不再丢、任务槽不双占）。
  - **mesh**：Channel.send 帧序 AAD 移入锁内（并发 Send 竞态 + 误拆链）；
    handleUpload 绕过 mesh_access=ro 收口（+单 sid 总量上限）；linkLoop
    退出自摘残尸条目（peer 短暂离线后自动链接不再永久失效）；.mesh-share
    NVS dump / .flash-upload 镜像 / dlAuth token 全生命周期回收（TTL +
    用后即删 + 启动清扫）；加固批（会话重放 salt 查重 / registerIncoming
    端口精确匹配 / Call 整体 deadline + AggregateStatus 竞态 / pending
    TTL / Windows 保留设备名 / 单连接单尾随）。
  - **cli/config/board/logstore**：selftest 轮转文件名正则与 logstore 实际
    命名对齐（此前恰在日志量最大的板子上失效）+ 跨包契约测试；
    config.example.json 去注释可解析 + 补齐 6 个已实现字段（README 引导
    cp 的示例此前首跑即报错）；未知配置键告警（typo 不再静默）；selftest
    --files 与 tray --poll-ms 下界钳制；Windows 控制台 UTF-8 代码页；
    board dump 参数校验传播（顺带修掉 Plan() NVS 分支恒报假错的潜伏
    bug）；NVS 掩码正则补 psk/cred/auth；SweepRetention 删除失败可见化；
    README 补 mesh 信任模型与 Windows 控制通道边界一节。
  - 工程侧：golangci-lint v2.15 适配（error 通道信号语义修正 + 静态门禁
    tagged switch）；CI 三平台矩阵 + lint + 80% 覆盖率门禁全绿；Windows
    真机（2 板在采 + 4 节点 mesh 互通）与 WSL Linux 全量 -race 验证。

- feat(cli): **`selftest [RE]` 子命令——固件自检行聚合与异常发现**（工作区
  "固件自检行"规范的配套工具端）：反向检索各设备归档日志里最近一次开机的
  `SELFTEST:` 行（板/flash/PSRAM/传感器/WiFi 扫描体检证据，同次开机相邻行
  自动聚组、跳过 ANSI 色彩码），附常识性异常提示——传感器未检出/PSRAM 未
  起来/空口全聋（aps=0）/配置网信号弱（≤-75dBm）。只读日志不动串口；
  四个相机仓 + usb-webcam 固件已落地该规范（2026-10-10）。
- feat(web): **面板信息架构重排（日常操作优先 + 配置速览）**——以"打开就
  能干活、常用操作一步直达、配置看得见"为目标重排三个视图：设备卡常用
  操作收敛为一行四钮（暂停/日志/刷机/更多），让口、软重连、USB 重置、
  设备身份、看波形收进「更多」弹出菜单（点外部/Esc 关闭，整页只开一个）；
  日志窗格头部重排为单行（色点+名称+tty/peer+状态+速率+动作），刷机/波形
  用文字按钮取代单字，窄屏不再换行叠字；布局切换（并排/合并）改为分段
  控件；日志/波形页顶部工具条由两行杂排改为"选择行 + 控制行"两条；仪表盘
  新增**运行配置速览**卡（右栏，root/波特率轮询/轮转保留/mesh/esptool/
  版本），头部新增「⚙ 配置」打开**只读配置速览**弹窗（日志与留存/刷机编排/
  事件与命名/mesh 四组全量字段，密钥只显 SHA-256 指纹前 8 位；后端新增
  `GET /api/config`，cli 层组装脱敏、web 不理解 config 结构，依赖单向不
  破）；刷机弹窗重做：镜像文件 / ESP-IDF 构建产物二选一分段切换 + .bin
  拖放区 + 已选文件列表（可单删，动态 offsets 占位）；mesh 远程设备上线
  立即进日志/波形工作台（原先要等下轮 status 轮询）；新快捷键 `c` 开关
  配置速览；新文案 82 键全部过 i18n 门禁（中英同步）。顺带修复
  i18n_test.go 分词器 mojibake bug（`buf += string(byte)` 把多字节字符
  拆碎 → Han 检测永远失灵、t() 字典校验对中文串形同虚设——按字节累加
  修复后门禁首次真正覆盖 JS 内全部中文文案）。

- feat(web): **面板实操体验优化（键盘直达 + 防误触 + 状态可视化）**——按
  实际使用摩擦逐项修：键盘直达（`1/2/3` 切视图、`/` 聚焦日志搜索、`F` 大图
  冻结、`Esc` 关弹窗/退出输入，输入态与弹窗打开时不抢键，帮助页新增快捷键
  一节）；日志窗格头部 ✕ 一键取消勾选关闭窗格（原先要去顶部 chips 里找）；
  「开始刷写」前确认弹窗（peer · 正则 · 镜像清单，防预填正则误触直接开刷）；
  daemon 失联时连接指示变红 + 顶栏红边警戒、恢复自动消退；冻结按钮带
  琥珀色激活态；KPI「接入设备/采集中」可点击直达日志页、mesh KPI 滚动到
  mesh 区；搜索框聚焦展宽（150→260px）；顶栏窄窗自动换行。新文案全部过
  i18n 门禁（中英同步）。

- feat(web): **面板国际化（中/英）**——头部「EN/中文」一键切换，首访按浏览器
  语言自动选择，选择持久化 localStorage。架构为 gettext 风格：中文原文即键，
  `internal/web/i18n-en.json`（316 键）是唯一字典，服务端随 `<head>` 内联注入
  （`window.I18N_EN`）；动态模板一律 `t("原文")`，静态壳在启动时 DOM 遍历翻译
  （此法切换 = 改存储 + 整页 reload，与面板自愈同模式，无回译状态机）。面板
  指纹（panel-rev）扩展为覆盖 HTML+字典字节——补翻译同样触发旧页自愈刷新。
  完整性由 i18n_test.go 门禁静态保证：JS 词法器（字符串/注释/模板插值感知）
  断言代码态无裸汉字、含汉字字符串必为 t() 实参且键在字典；静态壳每个含
  汉字的文本节点/title/placeholder 必有翻译；en 值不得含汉字。设备日志与
  正则匹配内容永不翻译。

- feat(mesh): **节点接入权限模式 `mesh_access`（TDD 开发）**——每个节点声明
  自己对 mesh 的暴露方式：`"rw"`（默认，可写=现状全权）或 `"ro"`（只读接入）。
  ro 节点上，远端 peer 仅能**读**（status / facts / 日志尾随 / 身份事实），
  一切写命令（pause/resume/proxy/release/reopen/reset/flash/board）与数据
  隧道（at --peer / mesh forward，直写串口）在 mesh 入站咽喉统一拒绝，业务
  handler 根本不被触达；本机 ctl socket / 面板不受影响。接入模式随 status
  响应传播（`Response.Access` → `PeerStatus.Access`），面板 mesh 区给 ro 节点
  显示「🔒 只读」徽标，被拒命令的 toast 明确指向只读模式。测试先行
  （access_test.go 4 例：ro 拒写放读 / rw 不变 / 模式传播 / 隧道拒绝 +
  config 解析），红→绿全流程。

- feat(facts/web): **设备身份自动采集（L0/L1/L2 三层）**——插上主板即识别、
  面板展示、mesh 全网统一：
  - **L0 被动事实引擎**（internal/facts）：从常开日志流零打扰提取身份事实
    （芯片族/ROM 版本、复位原因、PSRAM、WiFi 信道、IP、SSID），每条带证据行
    与来源（log/dev/probe 三级优先级：固件自述 > 探测 > 日志），按设备持久化
    `<root>/<dev>/info.json`；collector 启动时从日志末尾回灌 256KB——守护重启
    /换名继承秒级恢复身份。规则表全部用真机日志行校准（含 ANSI 剥离与
    esptool v4/v5 两种输出格式）
  - **L1 深度识别**：面板身份弹窗一键 esptool `flash_id` 探测（复用 board
    编排与刷机 SSE 弹窗；确认提示会复位板子），芯片修订/MAC/flash 容量/器件
    ID 自动回填 facts（origin=probe）；`/api/board` 本地 + mesh 远端同权
    （daemon 层新增 esptool 配置回落——web 直调路径此前不经 config 合并，
    PATH 上的坏 pip 残壳会静默 exit 1，真机踩坑）
  - **L2 #DEV 固件自述契约**：固件输出 `#DEV model=.. fw=.. flash=.. psram=..
    mac=.. ip=.. ssid=..`（开机+周期），facts 最高优先级解析——参考实现已进
    esp32-s3-zero/env-station（相机仓待同步）
  - **UI/协议**：DevState 新增 `info` 摘要（随 mesh 聚合自动全网广播）；设备
    卡/mesh 行身份摘要行（SSID/IP 默认掩码，详情表点击展开）；新 `facts`
    ctl 命令（本地+mesh 转发）返回全量事实含证据

- feat(daemon/web): **换板感知——同名牌下物理板更换写入 `[board-swap]` 事件**。
  背景真机场景：拔掉 esp32s3-jtag 换插另一块同型号板（都是乐鑫原生 USB、
  共享内置名），串口/数据层无缝继承（COM10→COM11、复位 banner、数据流全部
  跟上），但面板上"换板"完全不可见——名字/日志目录/曲线无缝延续。现在守护
  追踪每个名字的实例 key，同名换实例即写 `[board-swap] 物理板已更换：
  COM10 → COM11` 进设备事件流；面板事件时间线新增紫色「换板」刻度（图例同
  步），KPI 只计总数不算错误。回归测试 TestBoardSwapEvent。

- fix(mesh): **远程尾随跟错文件——"远端数据又断了"的总根因**。`latestTailFile`
  的排序是全路径字典序：`serial-20261005.log` > `serial-20261005.001.log`
  （'l' > '0'），**日志当天轮转后永远跟在读满的基础文件上**——初始回放一次
  末尾 16KB 后永久静默。相机板日志量大当天必轮转，所以远端波形/日志历来
  "只有开头一段"。改为与面板 `logSortKey` 同语义的 (日期, 数字后缀) 排序
  （回归测试 TestLatestTailFileRotation：基础/001/002/跨天/events 全场景）。
  配合 #39 重拨与本版新增的 TailStream 45s 空闲看门狗（半死 TCP 连接
  Recv 永久阻塞、重拨永不触发的兜底），跨节点重启实测：断 ~10s 后每 15s
  持续 +3~+11 帧稳定恢复。

- feat(web): **面板自愈刷新——守护换装后旧页面 1s 内自动升级**。背景：面板连发
  三版修复期间，用户浏览器还开着旧 JS 页（旧 bug 全在），"还是没修好"实为
  旧页在跑。服务端把嵌入 HTML 的 sha256 指纹注入 `<meta name="panel-rev">`
  并随 `/api/status` 下发；页面轮询比对自己的 meta 与服务端指纹，不符即
  `location.reload()`。只对带指纹的页面生效（本版起），无指纹的更旧页面不
  动作——不可能刷新循环。index 响应改 `Cache-Control: no-store`，浏览器绝不
  再端出缓存旧页。

- fix(web): **mesh 远端尾随断流自动重拨**——多路复用 `/api/live` 里远端子流的
  TailStream 在对端重启/断链后直接退出且无人重拨：连接本身因本地设备活跃而
  长存，EventSource 不会重连，全部远端板子的日志/波形**永久停更**（真机：
  peer 换装重启后远端停更 8 分钟才被发现）。现在远端子流 2s 退避重拨直到本
  SSE 客户端断开。顺带：窗口内无更新的命名通道键不再占泳道（开机一次性键
  如 quality=/framesize= 不再把位置通道挤成空白道）。回归测试
  TestLiveMultiRemoteTailRetry。

- fix(web): **命名通道全局聚合——"其它的波形不显示"的根治**。此前每台板子只画
  一个"最活跃帧型"的波形：ESP-IDF 日志 tag 众多（wifi/csi_motion/wclock…），
  只有刷得最凶的 tag 上位，其它 tag 的测量（如 wclock 温湿度）永远不显示；
  且 `T=28.1C` 这类带单位数值认不出。现在：
  - `key=数值` 类通道（score=/pkts=/T=/RH=…，含带单位）**跨帧型全局聚合**——
    每个 key 一条独立泳道，哪个 tag 输出、频率多低都照画不误；10 分钟无更新
    的 key 自动退场
  - 泳道模型重写：命名通道（按最近活跃排序）优先 + 当前帧型位置通道
    （tick/v2…）补足；小图最多 4 泳道、大图 8；悬停十字线按各泳道各自的
    时间戳取最近样本；CSV 导出含全部命名通道（每 key 一段）+ 位置通道段
  - 位置通道提取不再吞 `key=数值` 记号（同值双计数排除）

- fix(web): **波形三处修复（真机反馈：没数据 / 一切换就重来 / 看不到历史）**：
  - **ESP-IDF 日志行自动识别**——`I (2944) tag: msg` 一类行此前提取不出任何通道
    （只认记号式遥测/key=value），纯日志板子一幅波形也画不出；现在帧型为
    `级别·tag`，开机 tick 为第一通道，消息内独立数字顺次为通道（嵌在
    0x1F/abc12/1.5.2 里的数字被前后字符断言天然排除）
  - **帧型切换不再清空样本**——样本带帧型、绘制按当前帧型过滤；多帧型交替的
    板子（ESP-IDF 的 I/E 级别轮换）以前每次切换都 `samples=[]`，正是"一切换
    再回去就重来"的根因
  - **采样永不停 + 历史不裁剪**——冻结只冻结显示窗口（后台照常积累，恢复后
    间隙补全）；绘制端不再按"当前时窗×2"裁剪缓冲（以前 60s 窗积累的历史切到
    30min 窗早被裁掉，无法回看）；时间窗新增「全部」（自面板打开起，按条数
    WAVE_MAX=6 万样本封顶）；CSV 导出同规则按帧过滤

- feat(web): **首页改为多机日志工作台**——实干工具打开就能干活，仪表盘降为
  总览参考页：导航顺序改为 日志→波形→仪表盘，默认视图/兜底视图 = 日志
  （不再记忆上次页面，#dash 可直达仪表盘）；日志窗格头部补全轻量操作
  （暂停/恢复、软重连、刷机——本地与 mesh 远端同权，与仪表盘设备卡同一条
  ctl 通道），首页即全局操作台。

- fix(web): **多设备实时流改单连接多路复用 + 一轮可用性走查修复**（真机 4 节点
  6 板实测反馈）：
  - **架构修复：`/api/live` 单条 SSE 复用全部设备**——浏览器对同一 HTTP/1.1
    host 只有 ~6 条并发连接，每设备一条常开流在多板场景把连接池吃光（页面
    卡死、第二开面板连首页都打不开）。帧 `{"dev","chunk"}`，本地设备与 mesh
    远端同一管道；旧的单设备端点保留（API 兼容）。web: tailLiveDir 抽出复用
  - KPI 改**全网口径**（接入/采集/异常含 mesh 远端，悬停看本机/远程拆分），
    吞吐与事件只有本机数据，标签诚实标注"本机"
  - 日志并排窗格 330px → 44vh（单台独看 62vh）；合并流改**按台配额**（每台
    保底 N/台数 行再全局按时间归位），高产设备不再把安静设备刷出屏幕
  - 多选提速：chips 行加「全选/清空」；点设备卡 / 窗格标题 = 只看这台；chips
    加状态色点；大图工具栏加**设备下拉**随时换台（大图模式点 chips 同样切台）
  - 布局/行数/时间窗/视图选择全部持久化；波形帧名剥 ANSI 颜色码（自定义正
    则对干净文本写）；波形网格小图 140→160px

- feat(web): **面板三视图重构——仪表盘 + 多机日志 + 多机波形**。顶部导航切换
  （记忆上次页面，`#dash`/`#logs`/`#wave` 直达），从"单设备视角 + 底部折叠对比"
  升级为按任务分页的多机观测台：
  - **仪表盘**：KPI 指标条（接入设备/采集中/总吞吐/异常设备/近 30min 事件/mesh
    在线节点，纯前端聚合现有 status/events/mesh 数据）+ 设备卡 + 30 分钟事件
    时间线 + mesh 节点管理收敛一屏；静默 >5min 或重开 ≥3 计入"异常"标红，
    悬停看名单
  - **多机日志**：替代原"多设备对比"折叠条——勾选任意多台（含 mesh 远端）
    同时看，**并排**（每台一窗格，各带状态/速率/跳波形按钮）或**合并**（按
    [时间戳] 交织成一条流，每行彩色设备标签，崩溃行红显）；搜索/正则过滤 +
    高亮跨设备生效，行数 100~800 可选，导出所选设备缓冲
  - **多机波形**：**多机网格**一屏并排多台实时示波器（泳道/包络与单机同渲染核），
    点「大图」进单机分析（冻结/悬停十字线/高级提取/导出 CSV，提取策略按设备
    记忆、回到网格同样生效）；所有设备后台持续采样，切换/勾选不丢历史
  - **修复：mesh 远端设备的"全量/波形"从未接通**——ensureSerial 只给本地设备
    开常开 serial SSE，点远程设备只有事件流有数据；现在远程设备与本地同管线
    （peer 上线自动开流、消失关流）
  - **修复：行首 key=value 遥测画不出波形**——`t=23.4 h=55.0` 这类无帧型行的
    首记号被当帧型且每行都变，永远凑不满活跃帧；现在整行都算通道（帧型归一
    为 `#kv`），与帮助页"key=数字 → 命名通道"的文档行为一致
  - 移除：单设备"事件流" tab（仪表盘事件面板按 5s 轮询覆盖同数据）、设备下拉
    （多选 chips 取代）、底部对比折叠条（日志页并排取代）；后端 API 零变化

- feat(mesh): **自动链接与配对授权——mesh 的第二道门**。节点对发现的每个 peer（beacon/
  静态种子）自动拨链并保活（配对帧 + ping 心跳 + 读侧活性探针 + 指数重连退避）；
  被链接侧任何持钥来话即"敲门"：`pending` 名单 + 操作帧一律拒绝（拒绝信息附
  要跑的 approve 命令），owner 批准后 ≤ 一个敲门周期（30s）自动转正；撤销立即
  掐断活动连接、即时生效。授权表 `<root>/.mesh-peers.json`（approved/pending/
  revoked）重启不丢；`mesh_auto_approve: true`（默认 false）收回持钥即信任的
  旧行为。新增 `mesh pair`/`mesh approve`/`mesh revoke` 子命令、`mesh status`
  授权列（双向✓/已授/待批）、面板 mesh 区待授权横幅 + ✓/✗ 按钮、ctl 协议
  `mesh-pair`/`mesh-approve`/`mesh-revoke` 命令。测试：敲门/闸门/批准转正/
  撤销断链/持久化/auto-approve/beacon 自动链接/e2e 未授权首连拒绝全链。

- feat(web): **面板 LAN 访问指引与非回环绑定告警**——`web_addr` 设 `0.0.0.0:8801`
  即可在其它电脑的浏览器里用面板（mesh 开启时一台面板可见全部 peer 的板子）；
  面板无认证，非回环绑定时守护启动日志显式告警（只应在可信 LAN 用）。文档：
  README(en/zh) 面板节 + deployment(en/zh) "从其它机器访问面板"（含三平台防火墙）
  + configuration(en/zh) `web_addr` 行 + architecture(en/zh) 信任边界说明。
- feat(mesh): **多 PC mesh 互联——一台 PC 管理全网上每台 PC 接入的板子**。多台机器各配
  同一个 `mesh_key` 并 `mesh_enabled=true` 后:UDP beacon 互发现(定向广播、HMAC 指纹隔离
  不同密钥的实例、3 个间隔未见即过期、静态种子 `mesh_peers` 兜底 AP 隔离/跨网段),控制
  请求经 PSK 加密信道(PBKDF2-SHA256 600k 派生主钥、每连接 salt+HKDF 双向 AES-256-GCM
  子钥、帧序 AAD 防重放、自报 ts ±10min 容差)转发到对端执行——**远端 peer 是同一 ctl
  handler 的第三个前端**(与 ctl socket/Web 面板同构,零业务逻辑复制):
  - 全部控制命令加 `--peer <节点>`(status/pause/resume/release/proxy/reopen/reset/
    info/partitions/nvs/dump/at);`serialtap mesh status [--json]` 聚合全部 peer 及其
    设备,`mesh keygen` 生成口令,`mesh forward` 开本地隧道端点
  - 远程刷机:镜像在发起机读取→1MB 分块加密上传对端 `.flash-upload/mesh-<sid>/`→改写
    spec→对端走既有 flash 编排;`--args-file` 本地展开逐 bin 上传、chip 提示随迁
  - 远程 NVS dump:产物落对端 `.mesh-share/` 并凭一次性 token 取回本机(下载只认 peer
    自建产物——持钥者不能读任意文件);审计纪律:mesh 日志只记命令名/peer/字节数,
    帧体(可能含 NVS 值)永不落日志
  - 代理隧道:`at --peer`/`mesh forward` 把对端设备的透传端点桥进加密信道,发起侧得到
    本地 `127.0.0.1:<随机>` 监听,业务工具当本地串口用
  - Web 面板 mesh 区:peer 及其板子聚合展示、远程日志 SSE 尾随(`peer/dev` 复合键复用
    全套查看管线,波形照常可用)、远程暂停/软重连、刷机弹窗带目标节点选择器
  - 安全边界:默认关闭,未开启不开任何端口(回环-only 姿态不变);CLI 永不持有密钥
    (`--peer` 只是请求字段,转发在本地守护);密钥永不进日志/beacon/仓库。
    跨网数据全部 GCM 加密(镜像与 NVS 提取确实会过网——这正是功能本意)
  - 文档:README(en/zh)功能与配置速览、architecture/en+zh 设计节(为什么加密而非
    token、帧类型表、上传/下载安全模型)、control-protocol/en+zh `peer` 字段与 `mesh`
    命令、cli-reference/en+zh、configuration/en+zh 字段表、deployment/en+zh 三平台
    防火墙与 macOS 本地网络权限;config.example.json mesh 块

- feat(collector): **dtr_hold 配置 —— RP2040 CDC 的 DTR 判听适配** ——
  pico-sdk 的 USB CDC 以 DTR 判断"主机在听"，而 serialtap open 后默认
  释放 DTR/RTS（CH340 的 RTS 接 EN、乐鑫 USB-JTAG 有复位语义），两边
  一合：固件静默丢弃全部输出（2026-09-27 rp2040-zero 实测：板端 seq
  在涨、口上零字节）。新增 `dtr_hold` 设备正则列表（命中 tty / key /
  by-id / 名字任一即生效），open 后**保持** DTR+RTS 断言；默认空列表 =
  行为与历史版本完全一致。坏正则跳过并告警。双语文档同步
  （docs/{zh-CN,en}/configuration.md）
- feat(device): 内置命名规则 `rp2040-cdc`（VID 2e8a：pico-sdk stdio_usb
  `000a` / MicroPython `0003`/`0005`），README 与配置文档的内置规则表同步

- feat(web): **高级提取工作台 + 面板内置帮助页 + 波形观测指南** ——
  自动识别覆盖不了的场景给用户一条体面的高级路径：
  - **高级提取弹窗**（原折叠输入框升级）：常用模板一键填入（#S1 取
    RSSI / 行内第一个数字 / 行内全部数字 / t=h= 双通道）；**实时试跑**
    —— 对当前设备最近 20 行原始日志逐行提取，左边通道值右边原文，
    应用前先看见会得到什么；正则即时校验标红；「恢复自动识别」随时
    退回。无捕获组正则升级为全局命中各为一通道（与自动模式语义一致）
  - **内置帮助页**（面板右上角 ?）：三步上手 / 自动识别原理 /
    自定义正则教程 / 读图教程 / 功能速览 / 延伸文档链接
  - **双语文档**《波形观测指南》（docs/{zh-CN,en}/waveform-guide.md）：
    自动识别规则表、正则速查表与场景教程、泳道/包络/中心线/量程的读图
    方法与案例（RSSI 漂移、计数斜率、温度台阶）、常见问题排查表
  - 修复：applyXtr 引用未声明变量 waveReG（strict mode 抛 ReferenceError，
    自定义模式状态已切但弹窗不关）

- feat(web): **面板观测大礼包** —— 六项新能力 + 波形示波器零学习成本化：
  - **波形零配置自动识别**：不再需要写正则——自动按"帧型"（行首记号，如
    `#S1`）分帧，取近期最活跃帧型；`key=数值` 记号成为命名通道、纯数字
    记号成为位置通道（十六进制幅值块天然不是纯数字，自动排除）。
    自定义正则收进「自定义提取」折叠项作为逃生门
  - **波形美化**：通道改独立泳道（各自动量程、名/当前值/区间标注），
    每像素 min/max 包络降采样（高频不失真）+ 渐变填充 + 中心线，
    时间轴刻度网格，悬停十字线跨泳道读值
  - **设备健康指标**：卡片显示「静默 Xs」（最近读到字节距今，变色分级）
    与「重开 N」（断线重开次数）；守护链路新增 collector `Opens()/LastDataMs()`
    → ctl.DevState `opens`/`last_data` → `/api/status`（TestStatusHealthMetrics）
  - **写入速率迷你图**：每卡片 2 分钟 B/s sparkline（突发/静默/崩溃循环
    一眼可见，客户端环形缓冲）
  - **日志搜索**：正则（非法自动回退子串）过滤 + `<mark>` 高亮 + 命中
    计数（`2285/2370 行`）；修复开发中发现的非全局 exec 死循环冻页
  - **导出**：当前日志缓冲导出 .log；波形样本导出 CSV（表头带通道名）
  - **事件时间线**：最近 30 分钟每设备一行泳道，签名命中按崩溃/错误/
    生命周期着色，悬停看原文
  - **多设备对比面板**：可折叠，每设备一路迷你实时尾随并排（关闭即
    断开附加 SSE 流）
  - fix(cli,test): TestLoadCfgMerged 在 Windows 真机误读用户真实配置 ——
    os.UserHomeDir() 看 USERPROFILE 而非 HOME，测试补设 USERPROFILE 隔离
    （CI 无用户配置文件所以从未暴露）
  - 顺手补 `.hit` 命中行颜色规则（旧面板该 span 从未有过样式）

- feat(web): **波形观测图（通用示波器）** —— 日志区新增第三 tab「波形」：
  用户给提取正则（每个捕获组 = 一个通道；无捕获组则全局命中各为一通道，
  ≤8 路），面板把串口流变成滚动波形 —— 多通道各色、按通道归一化自动量程、
  时间窗 15s/60s/5min/30min、冻结/恢复、清除、实时 Hz 与 min~max 读数；
  供数前剥掉面板时间戳前缀（提取正则对准板子原始行）。**纯客户端实现**：
  数据源就是既有 serial SSE 流，解析/绘制全在浏览器 Canvas，守护进程零
  改动（serialtap 保持零业务逻辑——只观测、不解释）

- fix(web): 面板设备卡/下拉全空、无法切换主板 —— renderCards 里残留一处
  `querySelector('[data-a="view"]')` 空绑定（rebase 时卡片模板换掉了 view
  按钮、JS 行遗留），null.onclick 赋值抛 TypeError 使渲染在第一张卡片处
  中断，appendChild/syncDevSel 永不执行，异常又藏在 fetch 的 unhandled
  rejection 里无任何提示。删残行；新增 `TestIndexHTMLWiring` 接线一致性
  回归测试（index.html 里 JS 引用的每个 `[data-a=…]` 选择器与 `$("id")`
  元素必须真实存在，防此类模板/JS 漂移再次静默白屏；已实证对修复前版本
  报错）

- **文档全面双语化 + 三平台对齐**：`README.md` 重写为全英文（与
  `README.zh-CN.md` 成对，顶部语言互链）；`docs/en/` 与 `docs/zh-CN/`
  五对文档（architecture/cli-reference/configuration/control-protocol/
  deployment）同步到当前特性——三平台支持（删除"仅 Linux"残留）、
  安装包（win Inno/mac DMG/linux tar.gz）、Web 面板操作全覆盖与浏览器
  刷机、flash 多台默认拒绝门禁与 `--retries/--dry-run/--all` 全量 flag、
  身份派生命名后缀（取代旧的 `-2` 枚举后缀描述）、配置补
  `web_addr`/`flash_timeout_s`/`proxy_tap_exclude` 三字段、控制协议移植
  SSH 隧道远程刷写章节与 Windows Python 直连示例；`docs/` 根下三个旧版
  文档改为迁移跳转存根；CONTRIBUTING 更新包表（+web/tray）、CI 矩阵、
  版本注入说明，并确立"双语成对维护"规则

D
### 新增：主板操作台（读侧全覆盖 + 控制台注入）

- `serialtap nvs RE [--show-secrets]` —— NVS 提取解析：自动定位分区、解析命名
  空间/键/类型/值；凭据键默认掩码（`--show-secrets` 明文）。esp-idf v6 自带
  nvs_parser CLI 已失效，内置解析器按 nvs_types.hpp 布局实现、真机 dump 对账
  （命名空间定义 = ns0/u8 条目、变长值在 span 后续槽、span 槽不作为条目）。
- `serialtap partitions RE` —— 分区表读取解析；`serialtap info RE` —— 芯片/
  MAC/flash 容量；`serialtap dump RE <addr> <size> <file>` —— 任意区域原始
  导出（0600）。三者与 flash 同编排纪律：让口 → esptool → 回采，opMu 互斥、
  多台默认拒绝；读操作同样会让板复位（download 模式进出）。
- `serialtap at RE "AT+..." [--wait]` —— 经 proxy 透传注入控制台命令并回显
  响应，采集不打断、写入落档审计。
- 安全边界：NVS 值绝不进事件审计；dump 产物 0600 并提示勿提交；测试 fixture
  全合成（零真实凭据）。


- fix(ctl, windows): Close 的等待加上限 + 主动关闭已接受连接 —— Windows
  AF_UNIX 两个平台限制实测：`conn.Close()` 不中止在途 Read（handler 永久卡
  Scan，#14 并发测试挂死 600s）、对已关监听的 `connect()` 永久阻塞；测试侧
  拨号改带超时且先停拨号再 Close（Add/Wait 竞态覆盖不变，由 backlog 未注册
  连接承担）
- **合流 feat/sense-pipeline**（Web 观测面板 / Windows 一等支持 / reopen·reset
  自愈 / 代理透传 / flash 强化 / Wave·Tap Logo）与 macOS 支持线，详见下方两组条目
- **macOS 托盘「打开 Web 面板」按钮**：与 Windows 托盘同语义 —— `run` 内嵌启动的
  Web 观测面板（默认 `127.0.0.1:8801`，`--web off` / 配置 `web_addr` 可关）在
  菜单栏一键打开；面板关闭时按钮自动隐藏
- **macOS 支持**：设备枚举移植 —— 解析 `ioreg`（IOKit 注册表）取身份，
  USB `locationID` 为物理口 key（对齐 Linux by-path 语义），
  by-id 采用 `usb-<vid>_<pid>[-sn]` 风格与 Linux 配置规则互通；
  只枚举 USB 串口（cu.usb*/wch*/SLAB*/USA* 前缀，滤掉蓝牙等本机串口），
  ioreg 仅在端口集合变化时执行（稳态零开销）；
  ioreg 失败退化为 tty 名身份，不阻塞采集
- **macOS 菜单栏托盘**：`run` 默认进驻菜单栏（fyne.io/systray，darwin+cgo）——
  实时设备状态、暂停/恢复全部采集、打开日志目录、打开 Web 面板、退出；
  `run --no-tray` 无头模式；Linux/无 CGO 构建走桩实现，纯静态二进制承诺不变
- fix(ctl): unix socket 路径超长（BSD 104 字节上限）提前拦截并给出明确报错，
  此前 bind 只报 `invalid argument` 无法排查；测试路径在 darwin 上改用 /tmp 短路径

### 三平台发布工程：CI 出包 + mac/win 安装包 + Web 操作全覆盖

- **CI/Release**：`release.yml` 打 `v*` 标签 → Linux tar.gz（amd64/arm64，
  含 systemd 用户服务示例）、macOS .app+DMG（universal：amd64+arm64 lipo）、
  Windows Inno Setup 安装包 + 便携 zip；版本经 ldflags 注入 `cli.Version`，
  产物附 sha256sums。`ci.yml` 覆盖率门禁暂降为提示（基线 65%，见工作流注释）
- **托盘接线随 macOS 线合流**：macOS 菜单栏托盘采用 daemon 内嵌方案（`run`
  进驻菜单栏，Host 回调注入，见上方 macOS 条目），Windows `serialtap tray`
  不变；Linux 无 GUI 走桩实现。打包适配：mac .app 入口改为 `serialtap run`
  （即菜单栏），win 安装包快捷方式仍指 `serialtap tray`
- **Web 面板操作全覆盖**（`指令操作都能在 Web 上解决`）：设备卡新增
  让口 5m / 串口软重连 / USB 重置（UAC 提示确认）按钮；**刷机模态窗**——
  上传多镜像+偏移（或 flasher_args.json）→ 落盘 `root/.flash-upload/` →
  复用 daemon 编排（让口→esptool→回采）→ esptool 输出 SSE 实时回放，
  历史回放支持晚连接的浏览器；`/api/cmd` 白名单扩至 release/reopen/reset
  （flash 走专用 `/api/flash` 上传端点）

### 全新 Logo（Wave·Tap：方波 · 在线分接）

- 设计定稿 **Wave·Tap**：UART 方波横贯 + 低电平中点向下的抽头——串口
  电平的通用符号 × serialtap 的"在线分接"本职；深底圆角方应用图标，
  teal 抽头与面板主题色同族。6 个设计方向的变体存档于 `assets/logo/variants/`，
  展示页 `assets/logo/showcase.html`
- **Web 面板**：favicon（SVG data URI）+ 头部 logo 全部换新
- **托盘**：从程序化像素字 ICO 换成 `go:embed` 的多尺寸真 ICO
  （16/24/32/48/64/256），断连灰版同步替换；`assets/logo/gen.py`
  一键再生成（svglib + Pillow，纯 Python 工具链）并自动拷贝到 internal/tray
- **安装包/快捷方式**：直接引用 `assets/logo/icon.ico`（exe 资源图标
  可后续用 rsrc/goversioninfo 编入 .syso，暂未接）

### 软断开重连：串口层 `reopen` + USB 层 `reset`

> 分层自愈：设备在总线上时，不动手拔插就能从端口/驱动僵死里恢复。
> （设备整个消失在总线上仍无解——只能物理重插。）

- 新增 `serialtap reopen <正则> [--all]`（ctl `reopen`）：**串口层软断开重连**
  —— 采集器立即关口并**跳过退避**重开（自动重开路径是 5s 起步指数退避）。
  不改变所有权与暂停语义（与 `release` 不同）；会打断进行中的透传会话
  （客户端重连即可）。close/open 各带一拍复位脉冲——对 CH340/乐鑫原生
  USB 口等于顺带软重启板子（open-once 纪律的显式手动例外）
- 新增 `serialtap reset <正则> [--all]`（ctl `reset`，仅 Windows）：**USB 层
  软拔插**——让口 → `pnputil /restart-device <实例路径>`（禁用+启用设备
  节点，只动串口接口节点，JTAG 兄弟接口不受影响）→ 用自身枚举器确认重枚举
  → 回采。实测陷阱两条已吸收：pnputil **需管理员**（非提权守护自动弹 UAC
  提权重试，可取消）；失败时**退出码仍为 0**（成败只认输出标记 + 枚举复核）
- `reopen`/`reset` 与 flash 共用多设备门禁（未锚定匹配多台默认拒绝、列出
  设备名、`--all` 显式确认）——门禁从 flash 抽出为 `gateMulti` 共用
- ctl 协议新增 `reopen`/`reset` 命令（复用 `pattern`/`all` 字段），完整语义
  见 docs/en/control-protocol.md

### flash 失败自动重试（Windows CDC 瞬时失败）

- `serialtap flash` 客户端侧按次数重试（`--retries` 总次数默认 3、
  `--retry-wait` 间隔默认 5s）。动机：Windows 上 USB-CDC 设备复位/重枚举
  后的首次 open / SetCommState 常以 ERROR_GEN_FAILURE 瞬时失败（实测
  ESP32-S3 USB-Serial-JTAG），esptool 自身不重试——单发 CLI 一撞即退。
  每次重试都完整走一遍 让口 → esptool → 回采 编排（幂等）。守护进程
  不可达等传输层错误不重试（重试无益，立即失败）

### 多板同芯片并存的确定性（两板联调实战修复）

> 场景：一块在开发（esp32-s3-zero）+ 一块在测试（luatos 感知节点），两只
> 都是乐鑫原生 USB-JTAG（`303a:1001`）→ 同名 `esp32s3-jtag`，业务程序
> （homepulse）随机连到错误的板子上且沉默挂死。四层修复：

- **撞名后缀改为身份派生**：同名设备不再按接入顺序加 `-2`（换插顺序/重启
  会换主），改加 4 位 base36 散列 token（输入 = key + by-id，Windows 实例
  路径内嵌 MAC）——同一块板无论第几个接入、跨守护重启后缀一致；
  散列碰撞退回计数保底。双板并存请锚定后缀名或配置 `names`
- **全链路确定性排序**：`matches()` / `Status()` 按 key 排序返回——此前
  直接迭代 map，每次调用顺序随机，`ProxyStart` 返回的"第一个"端点、
  客户端取的"第一台"设备都在掷骰子；现在多设备处理顺序（flash 逐台序、
  proxy 端点归属、status 清单）全部确定可复现
- **`proxy start` 回报端点所属设备**：ctl 响应新增 `device` / `device_key`，
  客户端（homepulse）校验"拨的就是选中的那台"，设备清单变化竞态下
  张冠李戴当场报错
- **`flash` 多设备门禁**：pattern 匹配多台时**默认拒绝**并列出设备名
  （要求锚定或显式确认——CLI `--all` / ctl `all: true`）——多板同名时
  未锚定正则会把在测板拖进刷写序列（让口复位 + 错芯片镜像），实测事故

### Web 观测面板（`serialtap run` 内置）

- 新增 `internal/web`：默认 **http://127.0.0.1:8801/**（配置 `web_addr`，
  `"off"` 关闭；`run --web` 覆盖）—— 守护进程经手的一切可视化：
  设备卡（状态/代理徽标/写入速率/日志体积）、实时日志 SSE 尾随
  （全量/事件流双通道，自动跟随日轮转与大小轮转）、最近事件
  （签名命中 + 生命周期 + 刷机记录，命中高亮）
- 操作（按设备暂停/恢复、代理开/停）经与 ctl socket **同一条处理路径**
  转发，不引入第二套控制逻辑；flash/release 长操作面板拒绝（走 CLI）；
  仅监听本机回环，与 ctl socket 同信任域；**零业务逻辑，定位不变**
- 托盘新增「打开 Web 面板」菜单项（`tray --web off` 隐藏）
- **修复**：日志轮转后"最新文件"判定错误 —— 字典序把
  `serial-20260921.001.log` 排在 `serial-20260921.log` 之前（`.0` < `.l`），
  导致托盘「查看串口日志」在大小轮转后打开旧基础文件；改为按
  （日期, 数字后缀）语义比较（tray.LatestSerialLog 与面板 latestFile 同源修复）
- **修复（多设备切换不可用）**：设备卡每秒全量重建 DOM，进行中的点击落在
  已被替换的节点上被静默吞掉；且可点目标只有设备名小字/「查看日志」按钮，
  多板并存时难以切换查看。改为结构签名比对（无变化只就地更新数字，不重建
  DOM），整卡可点（操作按钮阻止冒泡），日志区新增**设备下拉**（与卡片
  双向同步），选中的设备拔出后自动回落到首台

### 透明 USB 代理（`serialtap proxy`）

> 以下实战问题在 ESP32-C3 真机联调（homepulse 感知管线）中发现并修复/验证。

- 新增 `proxy <设备正则>` 子命令：为匹配设备开一个 127.0.0.1 TCP 端点，
  业务程序（如 [homepulse](../homepulse) 感知引擎）经它直接读写板子串口 ——
  对程序等同直连 USB；`proxy <正则> --stop` 关闭
- 端口**不重开**：透传桥内嵌在采集器读循环（open-once 纪律保持，
  无复位脉冲）；设备→客户端字节镜像 + 客户端→设备写入全双工并发
- **tap 模式**：透传期间采集照常（双向流量按行落盘）；
  新配置 `proxy_tap_exclude` 可剔除高频遥测行（如 `"^#S1 "`）防刷盘，
  事件签名不受影响
- 单客户端语义（第二连接即关）；慢/死客户端 200ms 写超时自动摘除
- ctl 协议新增 `proxy` 命令（`action: start|stop`，响应带 `endpoint`），
  `status` 设备条目新增 `proxy` 字段；设备拔出/守护退出自动收口监听与会话
- 定位不变：**纯基础设施，零业务逻辑**——只搬字节，不理解协议

### Windows 托盘常驻（`serialtap tray`）

- 每台设备一个菜单项，**勾选框即"接入开关"**（勾选 = 采集中，点击即暂停/恢复该设备）
- 设备子菜单：查看串口日志（默认编辑器打开最新全量日志）、打开日志目录
- 全部暂停 / 全部恢复；守护进程未运行时菜单一键启动（后台无窗口）
- 悬停实时设备数；图标变灰 = 守护未连接；状态轮询带 3s 超时防被挂死守护拖死
- 与守护进程只经 ctl socket 通信；图标为程序化生成的 ICO（无外部资源文件）
- 新增依赖 `getlantern/systray`（Windows 侧纯 Win32 调用，无 CGO）

### 跨平台（真机实测修复）

- **复合设备识别**：ESP32 原生 USB（ESP32-C3 实测）的串口挂在注册表
  `VID_x&PID_y&MI_00` 接口子键下而非设备键下 —— 枚举已支持复合形态，
  且 Key 优先取父设备实例（MAC 序列号），换口不换身份、日志续写

### 代理刷固件强化

- **esptool 自动发现**：PATH → `~/.espressif/python_env` glob（尊重 `IDF_TOOLS_PATH`，
  多命中取最新）→ **eim 安装管理器布局**（解析 `eim_config.toml` 的工具根，实测
  `C:\Espressif\python_env`）→ Windows pip --user 目录 —— 未 source ESP-IDF 环境也能刷
- **并发互斥**：`flash`/`release`/`resume` 三者互斥，进行中立即报错（fail-fast）——
  修复两个 flash 或 flash+release 同时到达时双双让口、两个 esptool 抢同一口的竞态；
  resume 在刷写中途抢回口也被拒绝
- **撤销 pending release**：刷写开始时撤销匹配设备的限时 release，防止到期中途抢口
- **刷写超时兜底**：`flash_timeout_s`（默认 600s，显式 0 关闭）超时杀 esptool 进程
  并自动回采，挂死进程不再永远持有串口
- **`flash --dry-run`**：守护进程侧解析并回显每台匹配设备将执行的 esptool 命令，
  不动端口 —— 多设备正则刷写前预演
- **ctl 错误退出码**：`status`/`release`/`pause`/`resume` 收到服务端 ok:false 时
  退出码改为非零（此前只打 stderr 却退出 0，脚本化会误判成功）；`pause`/`resume`
  被服务端拒绝时不再回退文件直改模式、不再谎报成功
- events 审计：每次刷写记录完整 esptool 命令行（flash plan）
- 文档：远程刷写（SSH 隧道转发 ctl socket）用法

### 跨平台：Windows / macOS 支持

- **设备发现**：Windows 走注册表（`SERIALCOMM` 活口清单 +
  `Enum\USB` 树的 VID/PID/实例 ID），macOS 走 `cu.*` 设备名；
  稳定身份语义与 Linux by-path 一致（同型号不撞车、换口即换身份）
- **内置 VID:PID 命名规则**（ch340/ch343/esp32s3-jtag）三平台通用，
  by-id 规则未命中时套用
- **控制通道**：三平台统一 unix socket（Windows 10 1803+ AF_UNIX）；
  Windows 默认路径 `%LOCALAPPDATA%\serialtap\serialtap.sock`（父目录自动创建）
- **release 空闲自动回采**：Linux（/proc）与 macOS（lsof）支持；
  Windows 显式拒绝并提示改用 `--for` 限时回采（试开端口会给设备复位脉冲，不做）
- **测试全面跨平台**：假外部命令改为编译型（shell 脚本在 Windows 不可执行）；
  修复 5 个包的 Windows 失败用例；CI 增加三平台测试矩阵
- `flash` 刷写失败现在返回非零退出码（此前只打 stderr，脚本化会误判成功）
- Release 产物扩展到 linux/darwin/windows × amd64/arm64

## v0.1.0 (2026-09-20)

首个公开发布。

### 核心功能

- 热插拔自动采集：轮询发现 USB 串口（by-path 物理口身份，重枚举/同型号适配器不串台），
  每设备一个采集协程，插上即采、拔走即停
- 双通道日志：`serial-YYYYMMDD.log` 全量（毫秒级逐行时间戳）+
  `events-YYYYMMDD.log` 事件流（签名命中 + 采集器生命周期），按日 + 按大小轮转，
  保留期自动清理
- 错误签名引擎：ESP-IDF 常见故障行内置（`rst:0x`、`E (`、lwIP `accept (n)`、
  Guru Meditation、WDT、Backtrace 等），`signatures_extra` 正则扩展
- 刷写安全门：`pause`/`resume` 暂停清单，USB 刷机前让出串口
- **代理刷固件**：`flash` 一条命令完成让口 → esptool → 自动回采，进度流式回传；
  支持 `bin@offset` 多镜像与 ESP-IDF `flasher_args.json`
- **临时让口**：`release`（端口空闲 3s 自动回采 / `--for` 限时回采），
  经守护进程 unix socket 控制通道；`status` 查实时设备状态
- 离线分析：`analyze` 签名汇总（计数/首末时间/样本）、
  `decode-backtrace` addr2line 解码（自动发现 ESP-IDF 工具链，`elf_map` 按设备名配）
- 零丢失：跨块行拼装，端口关闭时残余半行以 `…partial` 标记落盘

### 设计纪律

- **open-once-and-hold**：open/close 串口都会给 CDC 设备一拍复位脉冲
  （含 ESP32-S3 原生 USB-JTAG，`rst:0x15` 实测），采集器每设备只 open 一次并持有
- **静默看门狗默认关**：只对保证有周期日志的设备显式开启，避免安静设备被复位循环

### 质量

- 测试覆盖率 87.3%，`-race` 干净；假端口注入驱动采集器全链路离线测试
- CI：golangci-lint + 测试（80% 覆盖门禁）+ 构建
- 实机验证：CH340 / CH343 / ESP32-S3 原生 USB-JTAG 三类适配器，
  systemd 用户级服务长期运行
