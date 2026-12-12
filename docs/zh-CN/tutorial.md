# 用户教程

从零到"插上板子就看见日志、能在浏览器里刷机"的完整路径。命令与字段的
完整参考见 [CLI 参考](cli-reference.md) / [配置](configuration.md)；
为什么这样设计见[架构](architecture.md)。

## 1. 五分钟上手

**安装**（[Releases](https://github.com/mickeyzzc/serialtap/releases) 页下载，
打标签自动构建）：

| 平台 | 产物 | 做法 |
|---|---|---|
| Windows | `serialtap-setup-<版本>.exe` | 一路下一步；开始菜单/桌面出现「serialtap 托盘」 |
| Windows | `*-portable.zip` | 解压即用，双击 `serialtap.exe` |
| macOS | `*.dmg` | 拖入应用程序，双击 = 菜单栏托盘 |
| Linux | `*.tar.gz` | 解压得二进制 + systemd 示例，见[部署](deployment.md) |

**打开**：Windows 双击图标 / 托盘快捷方式——托盘出现即自动启动守护进程
（多开有单实例守卫，再点只提示不重复）。也可以命令行 `serialtap run`。

**看日志**：浏览器打开 **http://127.0.0.1:8801/**。面板落在**总览**页；
插上任何 USB 串口板，1 秒内设备数 +1，开始滚动带毫秒时间戳的日志。日志同时
落盘 `~/serialtap-logs/<设备名>/serial-YYYYMMDD.log`（全量）与
`events-YYYYMMDD.log`（错误签名 + 生命周期事件）。

![总览](../images/panel-overview.png)

> Windows 杀软对无签名 Go 二进制偶有误报：把 `serialtap.exe` 加入信任区
> 即可（误报可向厂商提交）。

## 2. 面板导览

四个视图（顶栏切换，快捷键 `1/2/3/4`）：

- **总览**（落地页）：先看**问题中心**——需要处理的事全聚合在这里，每条带证据
  与一键修复（见下）。往下是健康 KPI、30 分钟事件时间线、mesh 拓扑、
  运行配置和快速上手清单。
- **设备**：管理页。设备表可搜索/按状态筛选，勾选行出现批量栏，点行打开单体
  调试详情（身份事实、实时日志尾巴、全套单机动作）。
- **日志**：多机工作台。勾选任意多台（含 mesh 远端）并排或合并查看；
  `/` 聚焦搜索。
- **波形**：`key=数值` 日志行自动成通道（`T=28.1C`、`score=0.42` 都认），
  网格一屏多台示波器，大图支持冻结、悬停读值与自定义提取正则
  （[波形指南](waveform-guide.md)）。

首次打开还会自动弹出四步**使用引导**（守护连接、设备、实时日志、问题中心），
并实时勾选状态。关掉后随时可从头部「指南」重开；总览页保留同状态的清单。

![使用引导](../images/panel-onboard.png)

![设备视图](../images/panel-devices.png)

![日志视图](../images/panel-logs.png)

![波形视图](../images/panel-waveform.png)

![配置速览](../images/panel-config.png)

### 怎么读问题中心

每条问题都有严重度、标题、一句解释、**证据行**（设备、端口、时长、原始报错）
和**动作按钮**。

| 级别 | 含义 |
|---|---|
| 严重（红） | 已经影响采集，或板子正在崩溃 |
| 注意（黄） | 需要现在看一眼 |
| 提示（蓝） | 上手建议 |

「待处理问题」KPI 只数严重 + 注意。常见条目：守护不可达、设备静默超过
5 分钟、重开 ≥3、采集暂停或串口让出、从未收到数据、mesh 节点离线、
待授权配对、近 30 分钟崩溃/错误。动作一般是就地修复（软重连、恢复、批准）
或跳到现场（只看该设备的日志、设备详情、事件时间线）。

## 3. 日常操作

- **暂停/恢复**：批量栏或详情页（等价于托盘菜单、`serialtap pause <RE>`；
  省略正则 = 全部设备）。
- **软重连**：串口层关开一轮（`serialtap reopen <RE>` / ⟳ 动作），不拆采集器
  ——治"板子假死"。
- **USB 重置**：Windows 上经 pnputil 重启 USB 设备节点（需 UAC），治
  "换固件后端口消失"。
- **让口**：把串口让给外部工具 5 分钟，到期自动回采（`serialtap release <RE>
  --for 5m`；Linux/macOS 还支持 `--until-idle` 空闲自动回采）。
- **批量操作**：在设备页勾选多台，用批量栏暂停/恢复、软重连、让口、代理、
  USB 重置或导出日志缓冲。mesh 远端设备也在列，命令自动转发到其节点。

**刷机**（面板或 `serialtap flash`）：弹窗里选**镜像文件**（多个 .bin 各配
offset）或 **ESP-IDF 构建产物**（flasher_args.json 自动展开）→ 确认清单 →
开始。守护编排「让口 → esptool → 回采」全程不打架，输出实时流回面板。
批量刷机会把所选设备按所属节点分组、逐组执行；「该节点全部设备」刷该节点
所有板子。命令行先 `--dry-run` 预览将执行的完整命令：

```bash
serialtap flash ch343 firmware.bin@0x10000 --dry-run
serialtap flash ch343 --args-file build/flasher_args.json
```

![刷机弹窗](../images/panel-flash.png)

## 4. 设备身份与开机体检

- **身份**在设备详情页：事实自动从日志 / 固件自述 / 深度识别积累，表格里每条
  都带证据行与来源。深度识别一键 esptool 探测（会复位板子）。
- **selftest**：`serialtap selftest [RE]` 聚合各板最近一次开机的
  `SELFTEST:` 自检行（板型/flash/PSRAM/传感器/WiFi 扫描），附异常提示——
  传感器未检出、PSRAM 没起来、空口全聋（aps=0）一眼可见。固件侧规范见
  各固件仓 AGENTS.md。

## 5. 多机 mesh

几台 PC 各插几块板，任一台面板看全网：

```bash
serialtap mesh keygen                      # 生成口令（所有机器同一个）
# 每台机器 config.json:
#   "mesh_enabled": true, "mesh_key": "<口令>", "mesh_name": "bench-a"
serialtap mesh status                      # 看发现的节点与授权态
serialtap mesh approve <节点ID>            # 对端敲门后批准（或面板 ✓）
serialtap status --peer bench-a            # 查看对端设备
serialtap flash --peer bench-a <镜像>      # 远程刷机（镜像自动加密上传）
serialtap at --peer bench-a <RE>           # 远程串口控制台
serialtap mesh code                        # 一台生成一次性配对码
serialtap mesh claim <码>                  # 另一台输入：双向批准
```

总览页显示整个 mesh 拓扑；待授权请求同时出现在问题中心，可直接批准/拒绝。
节点可声明 `"mesh_access": "ro"` 只读接入——远端只能看，写命令/隧道/上传
一律拒。信任边界与配对语义见[架构·安全模型](architecture.md#安全模型总览)。

需要集中管理授权时，指定**唯一一台**最高权限节点：`serialtap mesh authority init` 生成密钥，其余节点只 pin 公钥。面板 mesh 视图可从 authority 修改任意节点之间的授权（批准/撤销、只读/可写），并支持一次性配对码。

## 6. 常见问题速查

| 症状 | 处置 |
|---|---|
| Windows 打开后"没反应" | 看右下角托盘；杀软误报则加信任区 |
| 反复打开出现多枚图标 | v0.2.1 起有单实例守卫；旧版升级即可 |
| `run` 报"控制 socket 已被占用" | 已有实例在跑——`status` 即可；换 socket 用 `--sock` |
| 端口打不开（EBUSY） | 谁占着：`release` 让口 / `reopen` 软重连 / USB 重置 |
| mesh 节点互不可见 | 同一 `mesh_key`？AP 隔离用 `mesh_peers` 静态种子 |
| 升级后面板还是旧布局 | 指纹自愈会自动刷新；没有就强刷一次 |
| 日志在哪 | `<root>/<设备名>/`，默认 `~/serialtap-logs` |

更多：[部署（自启/磁盘）](deployment.md) · [控制协议（脚本集成）](control-protocol.md) ·
[贡献指南](../../CONTRIBUTING.md)
