package plugins

import "autoai/agent/internal/plugincontract"

// WidgetContent 描述宿主控件的数据绑定（action 跑插件 runtime.actions 取数）。
type WidgetContent = plugincontract.WidgetContent

// SessionFieldContribution 会话底栏选择字段：选项来自 content.action，显示 envKey 的当前值；
// 选值时执行 Action，入参 {value, item}，由脚本经 envPatch.session 写环境。
type SessionFieldContribution = plugincontract.SessionFieldContribution

// ViewContribution 内容区页签类型（embed 静态页，由 Host「+」菜单打开）。
type ViewContribution = plugincontract.ViewContribution

// OverlayContribution 输入框上方的表单面板（embed）；View 非空时接收绑定该 view 的插件工具调用。
type OverlayContribution = plugincontract.OverlayContribution

// CommandContribution 斜杠命令（仅已启用插件出现）。
type CommandContribution = plugincontract.CommandContribution
