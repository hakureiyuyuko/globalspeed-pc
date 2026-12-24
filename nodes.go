package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed nodes.json
var embeddedNodes embed.FS

// Node 对应官方节点表的字段；ID 是运行时下标（不来自官方表）。
type Node struct {
	ID       int    `json:"id"`
	CityID   string `json:"cityid"`
	GeoID    string `json:"geoid"`
	HostID   string `json:"hostid"`
	HostIP   string `json:"hostip"`
	Hostname string `json:"hostname"`
	Location string `json:"location"`
	Oper     string `json:"oper"`
	Pname    string `json:"pname"`
	Port     string `json:"port"`
}

var nodesSource string

// loadNodes 读取节点表：GNT_NODES 环境变量 → 可执行文件同目录 nodes.json →
// 当前目录 nodes.json → 内置（编译进二进制的 596 节点）。
func loadNodes() ([]Node, error) {
	var candidates []string
	if p := os.Getenv("GNT_NODES"); p != "" {
		candidates = append(candidates, p)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "nodes.json"))
	}
	candidates = append(candidates, "nodes.json")

	var data []byte
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil && len(b) > 50 {
			data = b
			nodesSource = p
			break
		}
	}
	if data == nil {
		if b, err := embeddedNodes.ReadFile("nodes.json"); err == nil {
			data = b
			nodesSource = "builtin"
		} else {
			return nil, fmt.Errorf("读取内置节点表失败: %w", err)
		}
	}
	var ns []Node
	if err := json.Unmarshal(data, &ns); err != nil {
		return nil, fmt.Errorf("解析节点表 %s 失败: %w", nodesSource, err)
	}
	out := ns[:0]
	for _, n := range ns {
		if strings.TrimSpace(n.HostIP) == "" {
			continue
		}
		if n.Port == "" {
			n.Port = "65499"
		}
		n.ID = len(out)
		out = append(out, n)
	}
	if len(out) < 50 {
		return nil, fmt.Errorf("节点表数量异常: %d", len(out))
	}
	return out, nil
}

// filterNodes 按公共筛选条件过滤节点。
func filterNodes(nodes []Node, province, oper, search string) []Node {
	kw := strings.ToLower(strings.TrimSpace(search))
	var out []Node
	for _, n := range nodes {
		if province != "" && !strings.Contains(n.Pname, province) {
			continue
		}
		if oper != "" && n.Oper != oper {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(n.Hostname + " " + n.HostIP + " " + n.Pname + " " + n.Location)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}
