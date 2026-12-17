package kernel

// SecretMask 回显给浏览器的密钥占位；写回时原样带回表示保留原值。
const SecretMask = "********"

// envRule 按 env.schema 判定一个值里的密钥位置：x-secret 的字符串掩码回显；
// 数组项按 items.properties 递归，x-itemId（默认 id）用于写回时与原有项对应。
type envRule struct {
	secret bool
	itemID string
	items  map[string]envRule
}

func envRuleOf(prop map[string]any) envRule {
	r := envRule{secret: prop["x-secret"] == true}
	items, _ := prop["items"].(map[string]any)
	props, _ := items["properties"].(map[string]any)
	if len(props) == 0 {
		return r
	}
	r.items = make(map[string]envRule, len(props))
	for key, raw := range props {
		sub, _ := raw.(map[string]any)
		r.items[key] = envRuleOf(sub)
	}
	r.itemID, _ = prop["x-itemId"].(string)
	if r.itemID == "" {
		r.itemID = "id"
	}
	return r
}

// redact 可回显给浏览器的副本：非空密钥换成掩码。
func (r envRule) redact(v any) any {
	switch {
	case r.secret:
		if s, _ := v.(string); s != "" {
			return SecretMask
		}
		return v
	case r.items != nil:
		return mapItems(v, func(item map[string]any) map[string]any {
			out := make(map[string]any, len(item))
			for key, value := range item {
				out[key] = r.items[key].redact(value)
			}
			return out
		})
	}
	return v
}

// restore 把写入值里仍为掩码的密钥位置换回已存值 prev；已存值里没有对应项时该位置为空。
func (r envRule) restore(prev, v any) any {
	switch {
	case r.secret:
		if v == SecretMask {
			return prev
		}
		return v
	case r.items != nil:
		prevByID := map[string]map[string]any{}
		mapItems(prev, func(item map[string]any) map[string]any {
			if id, _ := item[r.itemID].(string); id != "" {
				prevByID[id] = item
			}
			return item
		})
		return mapItems(v, func(item map[string]any) map[string]any {
			id, _ := item[r.itemID].(string)
			old := prevByID[id]
			out := make(map[string]any, len(item))
			for key, value := range item {
				if restored := r.items[key].restore(old[key], value); restored != nil {
					out[key] = restored
				}
			}
			return out
		})
	}
	return v
}

func mapItems(value any, fn func(map[string]any) map[string]any) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	out := make([]any, len(list))
	for i, raw := range list {
		if item, ok := raw.(map[string]any); ok {
			out[i] = fn(item)
		} else {
			out[i] = raw
		}
	}
	return out
}
