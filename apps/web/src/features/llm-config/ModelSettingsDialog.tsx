import { Modal } from '@/shared/ui'
import { ModelSettingsPanel } from './ModelSettingsPanel'

export function ModelSettingsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Modal
      open={open}
      title="模型设置"
      onClose={onClose}
      size="lg"
      dialogClassName="host-settings-dialog llm-settings-dialog"
      bodyClassName="host-settings-body"
    >
      <div className="host-bot-settings-pane">
        <ModelSettingsPanel />
      </div>
    </Modal>
  )
}
