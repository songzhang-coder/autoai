import { memo, type MouseEvent, type ReactNode } from 'react'
import { chatRepoFacade } from '@/features/workbench/ChatRepoFacade'
import { looksLikeDirectoryPath } from './chatFileLink'

type ChatFileLinkProps = {
  path: string
  line?: number
  children: ReactNode
  className?: string
}

function openPath(event: MouseEvent, path: string, line?: number): void {
  event.preventDefault()
  event.stopPropagation()
  void chatRepoFacade.openFileAt(path, line)
}

/**
 * 聊天区可点击文件路径：打开 Repo 编辑器对应位置。
 * 使用透明 button（非 ds-btn），样式由 chat-file-link 负责。
 */
export const ChatFileLink = memo(function ChatFileLink({
  path,
  line,
  children,
  className,
}: ChatFileLinkProps) {
  return (
    <button
      type="button"
      className={className || 'chat-file-link chat-file-link--button'}
      title={line != null ? `${path}:${line}` : path}
      onClick={(event) => openPath(event, path, line)}
    >
      {children}
    </button>
  )
})

/** Glob 的 path 不作为打开目标；Read/Write/Edit 的路径始终可点。 */
function isClickableFilePath(toolName: string, path: string): boolean {
  if (!path) return false
  if (toolName === 'Glob') return false
  if (toolName === 'Read' || toolName === 'Write' || toolName === 'Edit') return true
  return !looksLikeDirectoryPath(path)
}

/** 文件可点则渲染 ChatFileLink，否则纯文本。 */
export function PathOrText({
  toolName,
  path,
  line,
  children,
}: {
  toolName: string
  path: string
  line?: number
  children: ReactNode
}) {
  if (!isClickableFilePath(toolName, path)) {
    return <>{children}</>
  }
  return (
    <ChatFileLink path={path} line={line}>
      {children}
    </ChatFileLink>
  )
}
