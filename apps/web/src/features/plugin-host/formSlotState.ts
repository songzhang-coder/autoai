/**
 * 输入框上方 form 槽位的待答表单状态。
 *
 * 悬浮窗只在「当前会话里确实还有待答的 form 调用」时出现：
 * - 待答列表绑定会话：切会话后旧会话的待答调用不再参与渲染；
 * - 初次拉取带拉取代号：切会话 / 重拉之后回来的旧快照直接丢弃；
 * - 记录已收口（收到 result）的调用：初拉快照里的同一条不再复活。
 */

export type FormSlotState = {
  /** 待答表单所属会话；不同会话不共用。 */
  sid: string
  /** 拉取代号：每次按会话 + 槽位重拉时自增，旧快照按代号丢弃。 */
  gen: number
  /** 槽位键（插件 + 声明的 view）→ 待答调用 id，按开始顺序。 */
  ids: Record<string, string[]>
  /** 已收口的调用 id：初拉快照与实时 start 都不再加入。 */
  ended: Record<string, true>
}

/** 槽位键：一个插件声明的某个 view 在 form 槽位占一帧。 */
export function formSlotKey(plugin: string, view: string): string {
  return plugin + '\n' + view
}

/** 换会话或重拉：清空待答与收口记录，带上新的拉取代号。 */
export function formSlotReset(sid: string, gen: number): FormSlotState {
  return { sid, gen, ids: {}, ended: {} }
}

/** 把 id 加进某槽位；已存在或已收口的 id 忽略。 */
function withIds(state: FormSlotState, key: string, callIds: string[]): FormSlotState {
  const current = state.ids[key] || []
  const next = current.slice()
  for (const callId of callIds) {
    if (!callId || state.ended[callId] || next.includes(callId)) continue
    next.push(callId)
  }
  if (next.length === current.length) return state
  return { ...state, ids: { ...state.ids, [key]: next } }
}

/** 实时 start（form 动作）：只收当前会话的调用。 */
export function formSlotAddLive(
  state: FormSlotState,
  sid: string,
  key: string,
  callId: string,
): FormSlotState {
  if (state.sid !== sid) return state
  return withIds(state, key, [callId])
}

/** 初次拉取回来的待答调用：会话或代号对不上（已被更新的状态取代）时丢弃。 */
export function formSlotAddFetched(
  state: FormSlotState,
  sid: string,
  gen: number,
  key: string,
  callIds: string[],
): FormSlotState {
  if (state.sid !== sid || state.gen !== gen) return state
  return withIds(state, key, callIds)
}

/** 调用收口（result）：从所有槽位移除，并记下不再复活。 */
export function formSlotDrop(state: FormSlotState, sid: string, callId: string): FormSlotState {
  if (state.sid !== sid || !callId) return state
  const ids: Record<string, string[]> = {}
  let held = false
  for (const [key, list] of Object.entries(state.ids)) {
    const rest = list.filter((row) => row !== callId)
    held = held || rest.length !== list.length
    if (rest.length) ids[key] = rest
  }
  if (!held && state.ended[callId]) return state
  return { ...state, ids, ended: { ...state.ended, [callId]: true } }
}
