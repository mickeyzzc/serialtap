// fleet 配置层：可由任一节点下发、经 mesh 同步到全部节点并热生效的配置子集。
// 持久化在 <root>/.fleet-config.json（与 .mesh-peers.json 同目录），启动时覆盖
// config.json 里的同名热键；其余配置仍需重启守护。
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FleetFileName: fleet 覆盖文档（日志根目录下，0600）。
const FleetFileName = ".fleet-config.json"

// FleetConfig: 可热同步的配置子集。整份文档是权威值：字段缺省即空
// （例如 sinks 为空 = 关闭全部外发目标），不做逐键合并。
type FleetConfig struct {
	Sinks           []SinkConfig `json:"sinks"`
	ExtraSigs       []string     `json:"signatures_extra"`
	ProxyTapExclude string       `json:"proxy_tap_exclude"`
	Exclude         []string     `json:"exclude"`
	Names           []NameRule   `json:"names"`
}

// FleetState: 落盘文档（配置 + 版本/来源元数据）。
type FleetState struct {
	Rev       string      `json:"rev"` // FleetConfig 规范化 JSON 的 sha256 前 12 位
	UpdatedAt time.Time   `json:"updated_at"`
	UpdatedBy string      `json:"updated_by"`
	Config    FleetConfig `json:"config"`
}

// FleetOf: 从完整配置提取热键子集（fleet status 的基线）。
func FleetOf(cfg Config) FleetConfig {
	return FleetConfig{
		Sinks:           cfg.Sinks,
		ExtraSigs:       cfg.ExtraSigs,
		ProxyTapExclude: cfg.ProxyTapExclude,
		Exclude:         cfg.Exclude,
		Names:           cfg.Names,
	}
}

// Apply: 用 fleet 文档覆盖热键（其余字段不动）。
func (f FleetConfig) Apply(cfg *Config) {
	cfg.Sinks = f.Sinks
	cfg.ExtraSigs = f.ExtraSigs
	cfg.ProxyTapExclude = f.ProxyTapExclude
	cfg.Exclude = f.Exclude
	cfg.Names = f.Names
}

// Rev: 规范化 JSON 的 sha256 前 12 位（文档版本指纹，跨节点可比较）。
func (f FleetConfig) Rev() string {
	b, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

// FleetPath: 覆盖文档路径。
func FleetPath(root string) string { return filepath.Join(root, FleetFileName) }

// LoadFleet: 读取覆盖文档。文件不存在返回 (nil, nil)。
func LoadFleet(root string) (*FleetState, error) {
	if root == "" {
		return nil, nil
	}
	data, err := os.ReadFile(FleetPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st FleetState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("fleet 配置解析失败（%s）: %w", FleetPath(root), err)
	}
	return &st, nil
}

// SaveFleet: 原子写入覆盖文档（0600：sinks 里可能有 token）。
func SaveFleet(root string, st FleetState) error {
	if root == "" {
		return fmt.Errorf("fleet: 日志根目录为空")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := FleetPath(root) + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, FleetPath(root))
}

// RemoveFleet: 删除覆盖文档（不存在不算错）。
func RemoveFleet(root string) error {
	err := os.Remove(FleetPath(root))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
