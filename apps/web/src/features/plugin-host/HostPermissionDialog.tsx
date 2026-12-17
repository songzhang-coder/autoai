import type { ReactNode } from 'react'
import { Button } from '@/shared/ui'
import {
  permissionToolLabel,
  summarizePermissionInput,
  type HostPermissionRequest,
} from './hostPermission'

type HostPermissionDialogProps = {
  perm: HostPermissionRequest
  onAllow: (updatedInput?: Record<string, unknown>) => void
  onDeny: () => void
}

/** Host 权限层：普通工具确认。 */
export function HostPermissionDialog({
  perm,
  onAllow,
  onDeny,
}: HostPermissionDialogProps) {
  return (
    <HostAskCard
      title={'允许 ' + permissionToolLabel(perm.toolName) + '？'}
      subtitle={perm.toolName}
      description={perm.description || ''}
      detail={summarizePermissionInput(perm.input)}
    >
      <Button variant="ghost" className="host-perm-deny" onClick={onDeny}>
        拒绝
      </Button>
      <Button variant="ink" className="host-perm-allow" onClick={() => onAllow()}>
        允许
      </Button>
    </HostAskCard>
  )
}

type HostAskCardProps = {
  title: string
  subtitle?: string
  description?: string
  detail?: string
  children: ReactNode
}

/** 权限确认遮罩卡片。 */
export function HostAskCard({
  title,
  subtitle,
  description,
  detail,
  children,
}: HostAskCardProps) {
  return (
    <div className="host-perm-overlay" role="dialog" aria-modal="true">
      <div className="host-perm-card">
        <h3>{title}</h3>
        {subtitle ? <p className="host-perm-tool">{subtitle}</p> : null}
        {description ? <p className="host-perm-desc">{description}</p> : null}
        {detail ? <pre className="host-perm-input">{detail}</pre> : null}
        <div className="host-perm-actions">{children}</div>
      </div>
    </div>
  )
}
