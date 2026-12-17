import { describe, expect, test } from 'bun:test'
import {
  baseName,
  chainOf,
  childDirNames,
  isValidDirInput,
  joinDir,
  normDir,
  parentDir,
  validFolderName,
} from './dirPath'

describe('dirPath', () => {
  test('normDir 规整多段路径，非法落回根', () => {
    expect(normDir('')).toBe('.')
    expect(normDir('./apps//server/')).toBe('apps/server')
    expect(normDir('apps\\server')).toBe('apps/server')
    expect(normDir('a/../b')).toBe('.')
  })

  test('isValidDirInput 拒绝 ..', () => {
    expect(isValidDirInput('a/b')).toBe(true)
    expect(isValidDirInput('a/../b')).toBe(false)
  })

  test('parentDir / joinDir / baseName', () => {
    expect(parentDir('a/b/c')).toBe('a/b')
    expect(parentDir('a')).toBe('.')
    expect(parentDir('.')).toBe('.')
    expect(joinDir('.', 'a')).toBe('a')
    expect(joinDir('a/b', 'c')).toBe('a/b/c')
    expect(baseName('a/b')).toBe('b')
    expect(baseName('.')).toBe('')
  })

  test('chainOf 含根与自身', () => {
    expect(chainOf('.')).toEqual(['.'])
    expect(chainOf('a/b/c')).toEqual(['.', 'a', 'a/b', 'a/b/c'])
  })

  test('validFolderName', () => {
    expect(validFolderName('new')).toBe(true)
    expect(validFolderName(' ')).toBe(false)
    expect(validFolderName('..')).toBe(false)
    expect(validFolderName('a/b')).toBe(false)
  })

  test('childDirNames 只留非隐藏目录并排序', () => {
    const names = childDirNames([
      { type: 'dir', name: 'b' },
      { type: 'file', name: 'x.txt' },
      { type: 'dir', name: '.git' },
      { type: 'dir', name: 'A' },
    ])
    expect(names).toEqual(['A', 'b'])
  })
})
