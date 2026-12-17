import { describe, expect, it } from 'bun:test'
import { beatLabel } from './beatLabel'

describe('beatLabel', () => {
  it('names the intro turn 开工', () => {
    expect(beatLabel('intro')).toBe('开工')
  })

  it('names a scheduled wake Wake', () => {
    expect(beatLabel('wake')).toBe('Wake')
    expect(beatLabel('')).toBe('Wake')
  })

  it('names a scheduled dream Dream', () => {
    expect(beatLabel('dream')).toBe('Dream')
  })

  it('names an interrupted-turn resume Resume', () => {
    expect(beatLabel('resume')).toBe('Resume')
  })
})
