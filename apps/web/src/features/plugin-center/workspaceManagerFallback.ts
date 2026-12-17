/** 插件设置分区里是否已有插件贡献的工作环境管理（x-widget: workspaces）。 */
export function hasWorkspaceManagerSection(
  sections: ReadonlyArray<{ scalars: ReadonlyArray<{ widget?: string }> }>,
): boolean {
  return sections.some((section) => section.scalars.some((field) => field.widget === 'workspaces'))
}
