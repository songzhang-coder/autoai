import overview from './docs/overview.md?raw'
import quickstart from './docs/quickstart.md?raw'
import workspace from './docs/workspace.md?raw'
import chat from './docs/chat.md?raw'
import assistants from './docs/assistants.md?raw'
import prompting from './docs/prompting.md?raw'
import plugins from './docs/plugins.md?raw'
import im from './docs/im.md?raw'

export type PlatformDocGroupId = 'start' | 'workbench' | 'usage'

export type PlatformDoc = {
  id: string
  group: PlatformDocGroupId
  title: string
  /** 页头副标题 */
  lead: string
  markdown: string
  /** 搜索用 */
  keywords: string
}

export const PLATFORM_DOC_GROUPS: { id: PlatformDocGroupId; label: string }[] = [
  { id: 'start', label: '开始使用' },
  { id: 'workbench', label: '工作台' },
  { id: 'usage', label: '用法' },
]

export const PLATFORM_DOCS: PlatformDoc[] = [
  {
    id: 'overview',
    group: 'start',
    title: '概览',
    lead: 'autobot 是什么、文档怎么读、三个核心概念',
    markdown: overview,
    keywords: '文档 首页 hub 概念 工作环境 会话 插件',
  },
  {
    id: 'quickstart',
    group: 'start',
    title: '快速上手',
    lead: '从选环境到发出第一条有用的消息',
    markdown: quickstart,
    keywords: '入门 新手 第一次 安装 云桌面 本机',
  },
  {
    id: 'workspace',
    group: 'workbench',
    title: '工作环境',
    lead: '本机、云桌面、切换与远控',
    markdown: workspace,
    keywords: '终端 本机 云桌面 远控 解绑 在线 Android',
  },
  {
    id: 'chat',
    group: 'workbench',
    title: '会话与对话',
    lead: '发送、附件、上下文与权限',
    markdown: chat,
    keywords: '聊天 消息 撤回 纠正 停止 上传 粘贴 上下文 权限',
  },
  {
    id: 'assistants',
    group: 'workbench',
    title: '助手',
    lead: '岗位职责、时间线、下次醒来与长任务',
    markdown: assistants,
    keywords: 'bot 岗位 巡检 值班 唤醒 长任务',
  },
  {
    id: 'prompting',
    group: 'usage',
    title: '怎么提问',
    lead: '把任务写成可执行的说明书，附可粘贴示例',
    markdown: prompting,
    keywords: '提示词 prompt 示例 验收 纠正 @',
  },
  {
    id: 'plugins',
    group: 'usage',
    title: '插件与扩展',
    lead: '助手设置、页签、斜杠命令与能力地图',
    markdown: plugins,
    keywords: '商店 安装 更新 设置 页签 斜杠 命令 /plan',
  },
  {
    id: 'im',
    group: 'usage',
    title: 'IM 通道',
    lead: '安装 IM 插件、填入自己的凭据、绑到助手',
    markdown: im,
    keywords: 'IM 机器人 通道 插槽 凭据',
  },
]
