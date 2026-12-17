import { ChatFileLink } from '../ChatFileLinkAnchor'
import { parseGrepResultLine } from '../chatFileLink'

/** Grep 输出：可解析行渲染为可点击 path:line。 */
export function GrepResultLines({
  output,
  preClass,
}: {
  output: string
  preClass: string
}) {
  const lines = output.split('\n')
  return (
    <pre className={preClass + ' chat-tool-pre--grep'}>
      {lines.map((line, index) => {
        const parsed = parseGrepResultLine(line)
        if (!parsed) {
          return (
            <span key={index} className="chat-tool-grep-line">
              {line}
              {index < lines.length - 1 ? '\n' : ''}
            </span>
          )
        }
        const label =
          parsed.rest !== ''
            ? `${parsed.path}:${parsed.line}:`
            : `${parsed.path}:${parsed.line}`
        return (
          <span key={index} className="chat-tool-grep-line">
            <ChatFileLink path={parsed.path} line={parsed.line}>
              {label}
            </ChatFileLink>
            {parsed.rest !== '' ? parsed.rest : ''}
            {index < lines.length - 1 ? '\n' : ''}
          </span>
        )
      })}
    </pre>
  )
}
