import { describe, expect, it } from 'bun:test'
import { mergeFetchedSessionEnv } from './sessionEnv'

describe('mergeFetchedSessionEnv', () => {
  it('lets local composer selections win over a stale fetch', () => {
    expect(
      mergeFetchedSessionEnv(
        { TEST_ENV_HOST: '192.0.2.1', WS_GIT_BRANCH: 'dev' },
        { TEST_ENV_HOST: '10.0.0.1' },
      ),
    ).toEqual({ TEST_ENV_HOST: '192.0.2.1', WS_GIT_BRANCH: 'dev' })
  })

  it('fills an empty bucket from storage', () => {
    expect(mergeFetchedSessionEnv({}, { TEST_ENV_HOST: '192.0.2.1' })).toEqual({
      TEST_ENV_HOST: '192.0.2.1',
    })
  })

  it('keeps an explicit local clear over fetched value', () => {
    expect(
      mergeFetchedSessionEnv({ WS_GIT_BRANCH: '' }, { WS_GIT_BRANCH: 'dev8525' }),
    ).toEqual({ WS_GIT_BRANCH: '' })
  })

  it('does not invent a test env for a new empty session', () => {
    expect(mergeFetchedSessionEnv({}, {})).toEqual({})
  })
})
