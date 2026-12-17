package kernel

import (
	"strings"

	"autoai/agent/internal/agentloop/plugins"
)

// OwnsChannel 插件声明了通道或唤醒插槽。这些技能、目录和事件只进助手本尊。
func (p Plugin) OwnsChannel() bool {
	return PackageOwnsChannel(p.Package)
}

// PackageOwnsChannel 同 OwnsChannel，作用于已解析的插件包。
func PackageOwnsChannel(pkg plugins.Package) bool {
	return strings.TrimSpace(pkg.UI.ChannelSlots.Action) != "" || strings.TrimSpace(pkg.UI.WakeSlots.Action) != ""
}

type channelPlugin struct {
	rel  string
	root string
	env  string
}

// OmitChannelTools 从长任务运行时去掉通道/唤醒插件的技能和对应目录环境变量。
func OmitChannelTools(spec RuntimeSpec) RuntimeSpec {
	var chans []channelPlugin
	var keepRoots []string
	for _, p := range spec.Bundle.Plugins {
		root := spec.Bundle.Terminal.Path(p.Dir())
		if !p.OwnsChannel() {
			if root != "" {
				keepRoots = append(keepRoots, root)
			}
			continue
		}
		chans = append(chans, channelPlugin{
			rel:  p.Dir(),
			root: root,
			env:  PluginRootEnvPrefix + EnvName(p.Name()),
		})
	}
	if len(chans) == 0 {
		return spec
	}
	skills := make([]RuntimeSkill, 0, len(spec.Skills))
	dropSkillEnv := map[string]struct{}{}
	for _, sk := range spec.Skills {
		if skillOfChannel(sk, chans) {
			dropSkillEnv[SkillDirEnvPrefix+EnvName(sk.Name)] = struct{}{}
			continue
		}
		skills = append(skills, sk)
	}
	spec.Skills = skills
	if spec.Env == nil {
		return spec
	}
	env := make(map[string]string, len(spec.Env))
	for k, v := range spec.Env {
		env[k] = v
	}
	for _, c := range chans {
		delete(env, c.env)
	}
	for key := range dropSkillEnv {
		delete(env, key)
	}
	if len(keepRoots) > 0 {
		env[PluginRootsEnv] = strings.Join(keepRoots, spec.Bundle.Terminal.PathListSep())
	} else {
		delete(env, PluginRootsEnv)
	}
	spec.Env = env
	return spec
}

func skillOfChannel(sk RuntimeSkill, chans []channelPlugin) bool {
	for _, c := range chans {
		if c.rel != "" && (sk.Dir == c.rel || strings.HasPrefix(sk.Dir, c.rel+"/")) {
			return true
		}
		if c.root == "" || sk.Path == "" {
			continue
		}
		if sk.Path == c.root || strings.HasPrefix(sk.Path, c.root+"/") || strings.HasPrefix(sk.Path, c.root+`\`) {
			return true
		}
	}
	return false
}

// WithoutChannelSubscribers 去掉通道/唤醒插件的事件订阅。长任务调用 Emit 时用。
func WithoutChannelSubscribers(subs []Subscriber, pkgs []plugins.Package) []Subscriber {
	owned := map[string]struct{}{}
	for _, pkg := range pkgs {
		if PackageOwnsChannel(pkg) {
			owned[pkg.Name] = struct{}{}
		}
	}
	if len(owned) == 0 {
		return subs
	}
	out := make([]Subscriber, 0, len(subs))
	for _, sub := range subs {
		if _, ok := owned[sub.Plugin]; ok {
			continue
		}
		out = append(out, sub)
	}
	return out
}
