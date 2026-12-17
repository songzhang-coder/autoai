import { memo } from 'react'

type ToolShellDetailProps = {
  /** 完整命令正文（不含 `$` 前缀） */
  command?: string | null
  /** stdout / stderr 正文 */
  output?: string | null
  pending?: boolean
  isError?: boolean
  full?: boolean
}

/**
 * Bash 展开区：命令行样式，`$ command` 与输出分两行展示。
 */
export const ToolShellDetail = memo(function ToolShellDetail({
  command,
  output,
  pending,
  isError,
  full,
}: ToolShellDetailProps) {
  const cmd = String(command || '').trim()
  const out = String(output || '')
  const hasAnything = !!cmd || !!out || !!pending
  if (!hasAnything) return null

  const shellClass =
    'chat-tool-shell' +
    (full ? ' chat-tool-shell--full' : '') +
    (isError ? ' chat-tool-shell--err' : '')

  return (
    <div className={shellClass}>
      {cmd ? (
        <pre className="chat-tool-shell-cmd">{'$ ' + cmd}</pre>
      ) : null}
      {out ? (
        <pre
          className={
            'chat-tool-shell-out' + (isError ? ' chat-tool-shell-out--err' : '')
          }
        >
          {out}
        </pre>
      ) : pending ? (
        <div className="chat-tool-shell-pending">运行中…</div>
      ) : null}
    </div>
  )
})
