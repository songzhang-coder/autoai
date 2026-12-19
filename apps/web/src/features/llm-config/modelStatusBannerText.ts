import type { LLMStatus } from './api'

/**
 * 聊天区顶部的模型状态提示文案：
 * - 尚未取到状态 / 已配置：不显示（避免加载闪动与已就绪时打扰）；
 * - 未配置默认模型：提示首轮发送前先配置，并给出可点击动作。
 */
export function modelStatusBannerText(status: LLMStatus | null): string | null {
  if (!status) return null
  if (status.configured) return null
  return '尚未配置默认模型：现在发送会失败。请先打开「模型设置」添加服务商并设为默认模型（或在网关环境变量配置 LLM_*）。'
}
