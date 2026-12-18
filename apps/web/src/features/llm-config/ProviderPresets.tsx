import { PROVIDER_PRESETS, type ProviderPreset } from './modelSettings'

/** 「添加服务商」表单顶部的快捷预设按钮（只填协议/Base URL/建议模型名，不填 Key、不自动保存）。 */
export function ProviderPresets({ onPick }: { onPick: (preset: ProviderPreset) => void }) {
  return (
    <div className="llm-presets" role="group" aria-label="常见服务商预设">
      <span className="llm-presets-label">快速填入：</span>
      {PROVIDER_PRESETS.map((preset) => (
        <button
          key={preset.id}
          type="button"
          className="llm-preset-btn"
          data-preset={preset.id}
          onClick={() => onPick(preset)}
        >
          {preset.label}
        </button>
      ))}
    </div>
  )
}
