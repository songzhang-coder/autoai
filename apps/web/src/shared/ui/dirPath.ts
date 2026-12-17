/**
 * 目录对话框用的路径纯函数：目录一律是工作区相对路径，"." 为根，多段以 "/" 连接。
 */

export const ROOT_DIR = '.'

/** 规整输入：去 ./、尾 /、"." 段与反斜杠；空或含 ".." 的路径落回根。 */
export function normDir(value: unknown): string {
  const s = String(value ?? '').trim().replace(/\\/g, '/')
  const parts = s.split('/').filter((p) => p && p !== '.')
  if (!parts.length || parts.some((p) => p === '..')) return ROOT_DIR
  return parts.join('/')
}

/** 含 ".." 的输入不能当作目录（路径栏据此标红）。 */
export function isValidDirInput(value: unknown): boolean {
  const s = String(value ?? '').trim().replace(/\\/g, '/')
  return !s.split('/').some((p) => p === '..')
}

export function parentDir(dir: string): string {
  const d = normDir(dir)
  const i = d.lastIndexOf('/')
  return i < 0 ? ROOT_DIR : d.slice(0, i)
}

export function joinDir(dir: string, name: string): string {
  const d = normDir(dir)
  return d === ROOT_DIR ? name : d + '/' + name
}

export function baseName(dir: string): string {
  const d = normDir(dir)
  return d === ROOT_DIR ? '' : d.slice(d.lastIndexOf('/') + 1)
}

/** 根到 dir 的全部目录（含根与 dir 自身），面包屑与树展开共用。 */
export function chainOf(dir: string): string[] {
  const d = normDir(dir)
  const out = [ROOT_DIR]
  if (d === ROOT_DIR) return out
  let acc = ''
  for (const part of d.split('/')) {
    acc = acc ? acc + '/' + part : part
    out.push(acc)
  }
  return out
}

/** 新建文件夹的名字：单段、非空、不是 . / ..。 */
export function validFolderName(name: string): boolean {
  const n = name.trim()
  return !!n && n !== '.' && n !== '..' && !/[\\/]/.test(n)
}

/** 从目录列表里取出对话框展示的子目录名：只要目录，跳过隐藏目录，按名字排序。 */
export function childDirNames(entries: { type: string; name: string }[]): string[] {
  return entries
    .filter((e) => e.type === 'dir' && e.name && !e.name.startsWith('.'))
    .map((e) => e.name)
    .sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }))
}
