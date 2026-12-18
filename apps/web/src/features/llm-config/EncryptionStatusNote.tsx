import type { EncryptionView } from './modelSettings'

/** 状态卡里的单行加密状态（纯展示组件，可 SSR 渲染）。 */
export function EncryptionStatusNote({ encryption }: { encryption: EncryptionView }) {
  if (!encryption.label) return null
  return (
    <p className={`llm-encryption-note is-${encryption.tone}`} role="note">
      {encryption.label}
    </p>
  )
}
