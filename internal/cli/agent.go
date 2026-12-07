// AI agent 接入：mcp（stdio MCP 服务）与 logs（日志只读检索）子命令。
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/mickeyzzc/serialtap/internal/agent"
	"github.com/mickeyzzc/serialtap/internal/logquery"
)

// cmdMCP: 以 MCP（stdio）服务模式运行，stdout 只走 JSON-RPC 协议帧。
func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件 JSON")
	root := fs.String("root", "", "日志根目录")
	sock := fs.String("sock", "", "控制 socket 路径")
	parseFlags(fs, args)
	cfg, err := loadCfgMerged(*cfgPath, *root, 0)
	if err != nil {
		return err
	}
	return agent.Serve(os.Stdin, os.Stdout, agent.Options{
		Root:    cfg.Root,
		Version: Version,
		Sock:    *sock,
		Exclude: cfg.Exclude,
		Names:   cfg.Names,
		ElfMap:  cfg.ElfMap,
	})
}

// cmdLogs: 读取设备日志尾部或列出日志文件（只读，不动串口）。
func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	cfgPath := fs.String("config", "", "配置文件 JSON")
	root := fs.String("root", "", "日志根目录")
	lines := fs.Int("lines", 100, "每设备尾部行数")
	grep := fs.String("grep", "", "只保留匹配该正则的行")
	kind := fs.String("kind", "", "日志通道：serial | events（默认 tail=serial、--files=all）")
	filesOnly := fs.Bool("files", false, "只列日志文件，不读内容")
	jsonOut := fs.Bool("json", false, "输出 JSON（脚本/AI agent 消费）")
	pos := parseFlags(fs, args)
	devPat := ""
	if len(pos) > 0 {
		devPat = pos[0]
	}
	cfg, err := loadCfgMerged(*cfgPath, *root, 0)
	if err != nil {
		return err
	}
	devRe, err := logquery.Compile(devPat, "设备")
	if err != nil {
		return err
	}

	if *filesOnly {
		k := *kind
		if k == "" {
			k = "all"
		}
		files, err := logquery.Files(cfg.Root, devRe, k)
		if err != nil {
			return err
		}
		if *jsonOut {
			if files == nil {
				files = []logquery.FileInfo{}
			}
			out, _ := json.Marshal(map[string]any{"root": cfg.Root, "files": files})
			fmt.Println(string(out))
			return nil
		}
		if len(files) == 0 {
			fmt.Println("（无匹配日志文件）")
			return nil
		}
		fmt.Printf("%-18s %-7s %-9s %-7s %-10s %s\n", "DEVICE", "KIND", "DAY", "SUFFIX", "SIZE", "PATH")
		for _, f := range files {
			fmt.Printf("%-18s %-7s %-9s %-7d %-10d %s\n", f.Device, f.Kind, f.Day, f.Suffix, f.Size, f.Path)
		}
		return nil
	}

	grepRe, err := logquery.Compile(*grep, "grep")
	if err != nil {
		return err
	}
	tail, err := logquery.Tail(cfg.Root, devRe, *kind, *lines, grepRe)
	if err != nil {
		return err
	}
	if *jsonOut {
		if tail == nil {
			tail = []logquery.Line{}
		}
		out, _ := json.Marshal(map[string]any{"root": cfg.Root, "lines": tail})
		fmt.Println(string(out))
		return nil
	}
	if len(tail) == 0 {
		fmt.Println("（无匹配日志行）")
		return nil
	}
	for _, l := range tail {
		fmt.Printf("%-16s %s\n", l.Device, l.Text)
	}
	return nil
}
