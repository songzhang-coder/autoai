/** Beat → 时间线标题：intro 开工，wake Wake，dream Dream，resume Resume。 */
export function beatLabel(beat: string | undefined): string {
  switch (String(beat || '').trim()) {
    case 'intro':
      return '开工'
    case 'resume':
      return 'Resume'
    case 'dream':
      return 'Dream'
    default:
      return 'Wake'
  }
}
