package tools

// CallWithPluginMCPView 调用平台 MCP 工具。页签由用户打开；不再经 plugin.call 推给插件页。
func CallWithPluginMCPView(_ *Context, _ string, _ string, _ map[string]any, run func() Result) Result {
	return run()
}
