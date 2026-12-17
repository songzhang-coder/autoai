package kernel

import (
	"fmt"
)

// checkEnvDecl 插件自身的环境变量与脚本声明是否自洽：
// env.schema 不含平台保留键；设置表单的保存动作须已在 runtime.actions 声明；
// 页签订阅的键须为平台保留键或自有键。
func checkEnvDecl(p Plugin) error {
	ui := p.Package.UI
	actions := p.Package.Manifest.AutoAI.Runtime.Actions
	declared := func(what, action string) error {
		if _, ok := actions[action]; !ok {
			return fmt.Errorf("%s的动作 %s 未在 runtime.actions 声明", what, action)
		}
		return nil
	}
	for _, key := range ui.EnvKeys {
		if _, reserved := ReservedKeys[key]; reserved {
			return fmt.Errorf("env.schema 不能声明平台保留键 %s", key)
		}
	}
	if len(ui.Settings.Keys) > 0 {
		if err := declared("设置表单保存", ui.Settings.Action); err != nil {
			return err
		}
	}
	for _, view := range ui.Views {
		for _, key := range view.WatchEnvKeys {
			if _, reserved := ReservedKeys[key]; !reserved && ui.EnvProp(key) == nil {
				return fmt.Errorf("页签 %s 订阅的键 %s 须是平台保留键或 env.schema 里的键", view.ID, key)
			}
		}
	}
	return nil
}

// claimNames 按插件名顺序登记环境变量与 MCP server 名的归属；名字已被前面的插件声明时，后者进 Errors。
func claimNames(list []Plugin, errs []LoadError) ([]Plugin, []LoadError) {
	envOwner := map[string]string{}
	mcpOwner := map[string]string{}
	kept := make([]Plugin, 0, len(list))
	for _, p := range list {
		if conflict := firstClaimed(envOwner, p.Package.UI.EnvKeys, "环境变量"); conflict != "" {
			errs = append(errs, LoadError{Plugin: p.Name(), Err: conflict})
			continue
		}
		servers := make([]string, 0, len(p.Package.MCP))
		for _, s := range p.Package.MCP {
			servers = append(servers, s.Name)
		}
		if conflict := firstClaimed(mcpOwner, servers, "MCP server"); conflict != "" {
			errs = append(errs, LoadError{Plugin: p.Name(), Err: conflict})
			continue
		}
		for _, key := range p.Package.UI.EnvKeys {
			envOwner[key] = p.Name()
		}
		for _, name := range servers {
			mcpOwner[name] = p.Name()
		}
		kept = append(kept, p)
	}
	return kept, errs
}

// firstClaimed 第一个已被登记的名字对应的冲突说明；都未登记时返回空串。
func firstClaimed(owner map[string]string, names []string, what string) string {
	for _, name := range names {
		if prev, ok := owner[name]; ok {
			return fmt.Sprintf("%s %s 已归属插件 %s", what, name, prev)
		}
	}
	return ""
}
