package models

import "encoding/json"

// ParseSignHeaders 解析 SignConfig.Headers；不是 key-value JSON 回 nil
func ParseSignHeaders(raw string) map[string]string {
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}
