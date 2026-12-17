package channel

import (
	"encoding/json"
)

// mergeCursorCLIConfigHTTP1 合并已有 cli-config.json，只强制 network.useHttp1ForAgent。
// 生产路径由执行目标 runtime.cursor.prepareAuth 写入；本函数供单测锁定 JSON 形状。
func mergeCursorCLIConfigHTTP1(existing []byte) ([]byte, error) {
	doc := map[string]any{}
	if len(existing) > 0 {
		if err := json.Unmarshal(existing, &doc); err != nil {
			return nil, err
		}
	}
	net, _ := doc["network"].(map[string]any)
	if net == nil {
		net = map[string]any{}
	}
	net["useHttp1ForAgent"] = true
	doc["network"] = net
	if _, ok := doc["version"]; !ok {
		doc["version"] = 1
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
