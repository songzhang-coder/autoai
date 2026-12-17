type PagerProps = {
  page: number
  /** 总页数；0 表示未知（只给上一页 / 下一页）。 */
  totalPages: number
  /** 总条数；0 表示未知。 */
  total: number
  hasNext: boolean
  busy: boolean
  onPage: (page: number) => void
}

/** 页码序列：首尾页、当前页前后各两页，其余折叠为省略号（0）。 */
export function pageItems(page: number, totalPages: number): number[] {
  if (totalPages <= 7) return Array.from({ length: totalPages }, (_, i) => i + 1)
  const out: number[] = [1]
  const from = Math.max(2, page - 2)
  const to = Math.min(totalPages - 1, page + 2)
  if (from > 2) out.push(0)
  for (let p = from; p <= to; p++) out.push(p)
  if (to < totalPages - 1) out.push(0)
  out.push(totalPages)
  return out
}

/** 商店与合并请求的分页条：始终显示；只有一页时页码按钮置灰。 */
export function Pager({ page, totalPages, total, hasNext, busy, onPage }: PagerProps) {
  return (
    <nav className="pc-pager" aria-label="分页">
      {total ? <span className="pc-pager-gap">共 {total} 个</span> : null}
      <button type="button" className="pc-btn is-sm" disabled={busy || page <= 1} onClick={() => onPage(page - 1)}>
        上一页
      </button>
      {totalPages
        ? pageItems(page, totalPages).map((p, i) =>
            p === 0 ? (
              <span key={`gap-${i}`} className="pc-pager-gap">…</span>
            ) : (
              <button
                key={p}
                type="button"
                className={'pc-btn is-sm' + (p === page ? ' is-current' : '')}
                aria-current={p === page ? 'page' : undefined}
                disabled={busy && p !== page}
                onClick={() => onPage(p)}
              >
                {p}
              </button>
            ),
          )
        : <span className="pc-pager-gap">第 {page} 页</span>}
      <button type="button" className="pc-btn is-sm" disabled={busy || !hasNext} onClick={() => onPage(page + 1)}>
        下一页
      </button>
    </nav>
  )
}
