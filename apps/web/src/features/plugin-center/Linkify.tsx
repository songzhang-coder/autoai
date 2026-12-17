/** 把说明文字中的 http(s) 地址渲染成可点击链接。 */
export function Linkify({ text }: { text: string }) {
  const parts = text.split(/(https?:\/\/[^\s，。]+)/g)
  return (
    <>
      {parts.map((part, i) =>
        /^https?:\/\//.test(part) ? (
          <a key={i} href={part} target="_blank" rel="noreferrer">
            {part}
          </a>
        ) : (
          part
        ),
      )}
    </>
  )
}
