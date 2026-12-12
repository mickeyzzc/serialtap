package config

// Package config 定义 serialtap 的运行配置与加载。
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// NameRule: by-id 正则 → 设备目录名。配置里的规则优先于内置默认规则。
type NameRule struct {
	Match string `json:"match"`
	Name  string `json:"name"`
}

type Config struct {
	Root            string            `json:"root"`              // 日志根目录
	Baud            int               `json:"baud"`              // 串口波特率（USB-JTAG 板无意义但无害）
	PollMs          int               `json:"poll_interval_ms"`  // 热插拔轮询间隔
	SilentReopenS   int               `json:"silent_reopen_s"`   // 静默强制重开阈值（秒，0=关。只对保证有周期日志的设备开，见 collector.go）
	ReopenMinS      int               `json:"reopen_min_s"`      // 断线重开退避下限（秒）
	ReopenMaxS      int               `json:"reopen_max_s"`      // 断线重开退避上限（秒）
	RotateMB        int               `json:"rotate_max_mb"`     // 单文件大小轮转阈值
	RetentionDays   int               `json:"retention_days"`    // 日志保留天数（<=0 永久）
	Exclude         []string          `json:"exclude"`           // 忽略设备的正则（匹配 tty/by-id/by-path/名字任一）
	Names           []NameRule        `json:"names"`             // 设备命名规则
	ExtraSigs       []string          `json:"signatures_extra"`  // 追加事件签名正则
	ElfMap          map[string]string `json:"elf_map"`           // 设备名 → 固件 .elf（decode-backtrace 自动解码用）
	ControlSocket   string            `json:"control_socket"`    // 控制 unix socket（空 = 默认路径）
	Esptool         string            `json:"esptool_cmd"`       // 代理刷固件的 esptool 命令（空 = PATH/espressif 环境自动发现）
	FlashBaud       int               `json:"flash_baud"`        // 代理刷波特率（0 = esptool 默认）
	FlashTimeoutS   int               `json:"flash_timeout_s"`   // 单台设备刷写超时（秒，超时杀 esptool 并回采；显式写 0 = 不限时）
	ProxyTapExclude string            `json:"proxy_tap_exclude"` // 透传会话期间不落全量日志的行正则（如 "^#S1 " 剔除高频遥测；空 = 全落）
	DTRHold         []string          `json:"dtr_hold"`          // open 后保持 DTR+RTS 断言的设备正则（匹配 tty/by-id/by-path/名字任一）。默认全释放——CH340 的 RTS 接 EN；RP2040 pico-sdk CDC 以 DTR 判"主机在听"，释放即静默丢输出
	WebAddr         string            `json:"web_addr"`          // Web 观测面板监听地址（空 = 默认 127.0.0.1:8801；"off" = 关闭）

	// —— mesh：多台 PC 上的 serialtap 在局域网内互发现、互管理（默认关）——
	MeshEnabled           bool     `json:"mesh_enabled"`             // 总开关。开启后监听 mesh_port（TCP 控制信道 + UDP beacon 同号）
	MeshName              string   `json:"mesh_name"`                // 节点名（默认 hostname；node id 另有随机身份兜底防撞名）
	MeshPort              int      `json:"mesh_port"`                // mesh 端口（TCP 加密信道 + UDP 广播 beacon 同号，默认 8802）
	MeshKey               string   `json:"mesh_key"`                 // 预共享密钥口令。所有互管 PC 配同一值；beacon 只带 HMAC 指纹不带密钥
	MeshAccess            string   `json:"mesh_access"`              // 本节点接入权限："" / "rw" = 可写（默认，全权）；"ro" = 只读（远端仅能读状态/日志/身份，写命令与数据隧道全拒）
	MeshAnnounceS         int      `json:"mesh_announce_s"`          // beacon 广播间隔秒（默认 5；peer 超 3 个间隔未见即摘除）
	MeshPeers             []string `json:"mesh_peers"`               // 静态种子 peer（"host:port"，广播被 AP 隔离/跨网段时的兜底）
	MeshAutoApprove       bool     `json:"mesh_auto_approve"`        // 配对自动批准（false=同密钥节点敲门后须 mesh approve 才放行；true=回到 PSK-only 行为）
	MeshAuthorityPubKey   string   `json:"mesh_authority_pubkey"`    // 最高权限节点（authority）Ed25519 公钥（base64）。全网唯一单值 pin；空 = 未启用
	MeshAuthorityKeyFile  string   `json:"mesh_authority_key_file"`  // 仅 authority 节点：私钥文件路径（0600）；其余节点留空
	MeshNewPeerAccess     string   `json:"mesh_new_peer_access"`     // 新批准 peer 的默认接入级别：ro（默认，最小权限）/ rw；显式 --access 覆盖
	MeshAutoApproveAccess string   `json:"mesh_auto_approve_access"` // auto_approve 时授予的接入级别：空 = 跟随 mesh_new_peer_access

	// Warnings: 加载期告警（未知键等），非配置项。调用方（cli）负责展示。
	Warnings []string `json:"-"`

	// Sinks: 日志外发目标（可选）。每行日志异步转发到中心日志系统，
	// 队列有界、不阻塞采集。空 = 只落本地文件（默认行为）。
	Sinks []SinkConfig `json:"sinks"`
}

// SinkConfig: 一个日志外发目标的配置。Type 决定用哪些字段，其余留空即可。
// 全部导出器均为纯 Go 实现（HTTP / syslog），无需额外依赖。
type SinkConfig struct {
	Type    string `json:"type"`    // loki | victorialogs | elasticsearch | graylog | splunk-hec | otlp-http | syslog | datadog | prometheus
	URL     string `json:"url"`     // 服务地址（syslog 为 host:port 或 udp://host:port；prometheus 为 Pushgateway 基地址）
	Listen  string `json:"listen"`  // prometheus 拉模式：本机 /metrics 监听地址（如 127.0.0.1:9109；url 优先）
	Network string `json:"network"` // syslog: udp（默认）| tcp
	Index   string `json:"index"`   // elasticsearch 索引（默认 serialtap）
	Token   string `json:"token"`   // splunk HEC token / datadog API key
	Tenant  string `json:"tenant"`  // loki X-Scope-OrgID / victorialogs AccountID
	// Labels: 额外静态标签/字段（loki 进 stream labels，其余进结构化字段）。
	Labels map[string]string `json:"labels"`
	// Headers: 额外 HTTP 头（认证等）。
	Headers            map[string]string `json:"headers"`
	Username           string            `json:"username"`
	Password           string            `json:"password"`
	InsecureSkipVerify bool              `json:"insecure_skip_verify"` // 自签 HTTPS（仅测试/内网）
	TimeoutS           int               `json:"timeout_s"`            // 单次发送超时（默认 10）
	Batch              int               `json:"batch"`                // 每批条数（默认 200）
	FlushMs            int               `json:"flush_ms"`             // 批量间隔（默认 1000）
	Queue              int               `json:"queue"`                // 队列深度（默认 4096，满则丢弃并计数）
	Events             *bool             `json:"events"`               // 是否转发 events 通道（默认 true）
}

func DefaultConfig() Config {
	return Config{
		Root:              "logs",
		Baud:              115200,
		PollMs:            1000,
		SilentReopenS:     0, // 静默看门狗默认关：见 config 字段注释
		ReopenMinS:        5,
		ReopenMaxS:        60,
		RotateMB:          64,
		RetentionDays:     14,
		FlashTimeoutS:     600, // 10 分钟兜底；注意：LoadConfig 不回填此字段，显式 0 = 不限时
		WebAddr:           "127.0.0.1:8801",
		MeshPort:          8802,
		MeshAnnounceS:     5,
		MeshNewPeerAccess: "ro",
	}
}

// knownKeys: Config 的全部顶层 JSON 键。反射 struct 的 json tag 生成，
// 结构加字段自动跟上——没有第二份手工清单可失同步（issue #61）。
func knownKeys() map[string]bool {
	t := reflect.TypeOf(Config{})
	keys := make(map[string]bool, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}

// LoadConfig: 先填默认值，再用 JSON 覆盖，零值字段回填默认。
// 未知顶层键不报错（前向兼容），但记入 cfg.Warnings——typo 静默失效
// 比报错更难排查（issue #61）。
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	// 未知键检测：.Unmarshal 到 struct 会静默丢弃，这里对 raw map 复核一遍
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return cfg, err
	}
	known := knownKeys()
	unknown := make([]string, 0)
	for k := range raw {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown) // map 遍历无序，告警要稳定可读
	for _, k := range unknown {
		cfg.Warnings = append(cfg.Warnings,
			fmt.Sprintf("未知配置键 %q（已忽略——多半是拼写错误，全量字段见 config.example.json）", k))
	}
	def := DefaultConfig()
	if cfg.Baud == 0 {
		cfg.Baud = def.Baud
	}
	if cfg.PollMs == 0 {
		cfg.PollMs = def.PollMs
	}
	if cfg.ReopenMinS == 0 {
		cfg.ReopenMinS = def.ReopenMinS
	}
	if cfg.ReopenMaxS == 0 {
		cfg.ReopenMaxS = def.ReopenMaxS
	}
	if cfg.WebAddr == "" { // 显式 "off" 不回填（关闭面板）
		cfg.WebAddr = def.WebAddr
	}
	if cfg.RotateMB == 0 {
		cfg.RotateMB = def.RotateMB
	}
	if cfg.Root == "" {
		cfg.Root = def.Root
	}
	if cfg.MeshPort == 0 {
		cfg.MeshPort = def.MeshPort
	}
	if cfg.MeshAnnounceS == 0 {
		cfg.MeshAnnounceS = def.MeshAnnounceS
	}
	if cfg.MeshNewPeerAccess == "" {
		cfg.MeshNewPeerAccess = def.MeshNewPeerAccess
	}
	return cfg, nil
}

// DefaultConfigPath: 默认配置文件位置（存在才加载）。
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "serialtap", "config.json")
}
