import { memo, type ReactNode } from 'react'
import { formatToolInputBody } from './parseToolPayload'

type ToolJsonDetailProps = {
  /** 原始入参（JSON 字符串或其它正文） */
  input?: string | null
  /** 原始结果（优先 pretty JSON） */
  output?: string | null
  /** 自定义输出节点（如 Grep）；优先于 output */
  outputSlot?: ReactNode
  pending?: boolean
  isError?: boolean
  full?: boolean
  images?: Array<{ dataUrl: string }>
}

/**
 * MCP / 结构化工具展开区：入参与结果按 JSON 正文渲染。
 */
export const ToolJsonDetail = memo(function ToolJsonDetail({
  input,
  output,
  outputSlot,
  pending,
  isError,
  full,
  images,
}: ToolJsonDetailProps) {
  const inputText = formatToolInputBody(input)
  const outputText = formatToolInputBody(output) || String(output || '')
  const hasOutput = !!outputSlot || !!outputText
  const hasAnything =
    !!inputText || hasOutput || !!pending || !!images?.length
  if (!hasAnything) return null

  const rootClass =
    'chat-tool-json' +
    (full ? ' chat-tool-json--full' : '') +
    (isError ? ' chat-tool-json--err' : '')

  return (
    <div className={rootClass}>
      {inputText ? (
        <section className="chat-tool-json-block">
          <div className="chat-tool-json-label">input</div>
          <pre className="chat-tool-json-pre">{inputText}</pre>
        </section>
      ) : null}
      {outputSlot ? (
        <section className="chat-tool-json-block">
          <div className="chat-tool-json-label">output</div>
          <div className="chat-tool-json-slot">{outputSlot}</div>
        </section>
      ) : outputText ? (
        <section className="chat-tool-json-block">
          <div className="chat-tool-json-label">output</div>
          <pre
            className={
              'chat-tool-json-pre' +
              (isError ? ' chat-tool-json-pre--err' : '')
            }
          >
            {outputText}
          </pre>
        </section>
      ) : pending ? (
        <div className="chat-tool-json-pending">运行中…</div>
      ) : null}
      {images?.length
        ? images.map((img, i) => (
            <img
              key={i}
              className="chat-tool-shot"
              src={img.dataUrl}
              alt="snapshot"
            />
          ))
        : null}
    </div>
  )
})
