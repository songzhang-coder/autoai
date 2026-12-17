package kernel

import "strings"

// 技能文档里的脚本引用经环境变量定位插件文件：Bash 在会话目录执行，插件在工作空间 autoai-plugins/<name>/。
const (
	// PluginRootEnvPrefix 每个已装插件一枚：AUTOAI_PLUGIN_ROOT_<NAME>。
	PluginRootEnvPrefix = "AUTOAI_PLUGIN_ROOT_"
	// SkillDirEnvPrefix 每条技能一枚：AUTOAI_SKILL_DIR_<SKILL>。
	SkillDirEnvPrefix = "AUTOAI_SKILL_DIR_"
	// PluginRootsEnv 全部插件根目录，按插件名排序，以终端的路径列表分隔符连接。
	PluginRootsEnv = "AUTOAI_PLUGIN_ROOTS"
)

// EnvName 把插件名 / 技能名折成环境变量后缀：大写，非字母数字折成下划线。
func EnvName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(name)) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// pluginDirEnv 插件根与技能目录在终端上的绝对路径。
func pluginDirEnv(b Bundle, skills []RuntimeSkill) map[string]string {
	out := map[string]string{}
	roots := make([]string, 0, len(b.Plugins))
	for _, p := range b.Plugins {
		root := b.Terminal.Path(p.Dir())
		out[PluginRootEnvPrefix+EnvName(p.Name())] = root
		roots = append(roots, root)
	}
	if len(roots) > 0 {
		out[PluginRootsEnv] = strings.Join(roots, b.Terminal.PathListSep())
	}
	for _, sk := range skills {
		out[SkillDirEnvPrefix+EnvName(sk.Name)] = sk.Path
	}
	return out
}
