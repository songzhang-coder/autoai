import { describe, expect, it } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

/**
 * llm 插件持有 session.model：会话条选中服务商与每轮 turn.started 时，动作 syncModel
 * 按用户级 LLM_PROVIDERS 写会话级 LLM_*；Realtime 通话 / 快速模式读同一套。
 * Python 与 bash（Android）两份实现结果一致。插件取自 .plugins/llm。
 */
const pkgRoot = fileURLToPath(new URL('../../../../../.plugins/llm/', import.meta.url))

type Envelope = {
  v: number
  result?: Record<string, unknown>
  envPatch?: { session?: Record<string, string>; user?: Record<string, unknown> }
  error?: { message: string }
}

const implementations: Record<string, string[][]> = {
  listProviders: [
    ['python3', 'scripts/list_providers.py'],
    ['bash', 'scripts/list_providers.sh'],
  ],
  syncModel: [
    ['python3', 'scripts/sync_model.py'],
    ['bash', 'scripts/sync_model.sh'],
  ],
  saveSettings: [
    ['python3', 'scripts/save_settings.py'],
    ['bash', 'scripts/save_settings.sh'],
  ],
}

/** 每份实现各跑一次，断言输出一致并返回该信封。 */
function runAction(action: string, input: Record<string, unknown>, env: Record<string, string>): Envelope {
  const request = JSON.stringify({
    v: 1,
    action,
    input,
    session: { id: 's', cwd: '/w', workspace: '/w' },
    terminal: { id: 'docker', os: 'linux' },
    env,
  })
  const outs = implementations[action].map((argv) => {
    const run = spawnSync(argv[0], argv.slice(1), {
      cwd: pkgRoot,
      input: request + '\n',
      encoding: 'utf8',
      env: { ...process.env, PYTHONDONTWRITEBYTECODE: '1' },
    })
    expect(run.status).toBe(0)
    return JSON.parse(run.stdout.trim().split('\n').pop() || '') as Envelope
  })
  expect(outs[1]).toEqual(outs[0])
  return outs[0]
}

const providers = [
  {
    id: 'deepseek',
    provider: 'openai',
    baseUrl: 'https://api.deepseek.com/',
    defaultModel: 'deepseek-v4-flash',
    contextWindow: 1_000_000,
    apiKey: 'sk-test-"93b8\\x',
    authToken: '',
    models: [{ id: 'deepseek-v4-flash' }],
  },
  { id: 'claude', provider: 'anthropic', baseUrl: 'https://a.test', authToken: 'tok', models: [{ id: 'opus' }, { id: 'sonnet' }] },
]
const env = { LLM_PROVIDERS: JSON.stringify(providers) }

describe.skipIf(!existsSync(pkgRoot))('llm plugin session model contract', () => {
  const readJson = <T,>(rel: string) => JSON.parse(readFileSync(pkgRoot + rel, 'utf8')) as T
  const schema = () => readJson<{
    properties?: Record<string, { type?: string; items?: { required?: string[]; properties?: Record<string, Record<string, unknown>> } }>
  }>('env.schema.json')

  it('holds session.model and syncs the model from bot settings and on every turn', () => {
    const ui = readJson<{
      sessionFields?: unknown[]
      views?: unknown[]
      settings?: { keys?: string[]; action?: string }
      on?: { event: string; action: string }[]
    }>('ui.json')
    const manifest = readJson<{
      mcpServers?: string
      autoai?: { capabilities?: { session?: string[] }; runtime?: { actions?: Record<string, unknown> } }
    }>('.codex-plugin/plugin.json')
    expect(manifest.mcpServers).toBe('./.mcp.json')
    expect(manifest.autoai?.capabilities?.session).toEqual(['model'])
    expect(ui.sessionFields || []).toHaveLength(0)
    expect(ui.views || []).toHaveLength(0)
    expect(ui.on).toEqual([{ event: 'turn.started', action: 'syncModel' }])
    expect(ui.settings).toEqual({ keys: ['LLM_PROVIDERS'], action: 'saveSettings' })
    for (const action of Object.keys(implementations)) {
      expect(manifest.autoai?.runtime?.actions?.[action]).toBeDefined()
    }
    expect(schema().properties?.LLM_PROVIDER_ID?.type).toBe('string')
    expect(schema().properties?.VOICE_PROVIDER_ID).toBeUndefined()
    expect(schema().properties?.AGENTLOOP_CONTEXT_WINDOW).toBeUndefined()
    expect(schema().properties?.LLM_PROVIDERS?.type).toBe('array')
  })

  it('puts protocol first and gates chat vs realtime fields with x-when', () => {
    const item = schema().properties?.LLM_PROVIDERS?.items?.properties || {}
    expect(Object.keys(item)).toEqual([
      'id',
      'provider',
      'baseUrl',
      'defaultModel',
      'contextWindow',
      'apiKey',
      'inputCodec',
      'outputCodec',
      'voice',
    ])
    expect(item.apiKey?.['x-secret']).toBe(true)
    expect(item.id?.['x-hidden']).toBe(true)
    expect(item.provider).toMatchObject({
      title: '协议',
      'x-order': 1,
      enum: ['openai', 'anthropic', 'cursor', 'realtime-sts', 'openai-realtime', 'xai-realtime', 'stt-tts'],
    })
    expect(item.provider?.['x-enumLabels']?.['realtime-sts']).toBe('Realtime STS')
    expect(schema().properties?.LLM_PROVIDERS?.items?.required).toEqual(['defaultModel', 'provider'])
    expect(item.baseUrl).toMatchObject({ title: '地址', 'x-order': 2 })
    expect(item.baseUrl?.['x-when']?.provider).toContain('openai')
    expect(item.baseUrl?.['x-when']?.provider).not.toContain('cursor')
    expect(item.defaultModel).toMatchObject({ title: '模型', 'x-order': 3 })
    expect(item.contextWindow).toMatchObject({
      title: '上下文窗口',
      default: 1_000_000,
      'x-order': 4,
    })
    expect(schema().properties?.LLM_PROVIDERS?.items?.required).not.toContain('contextWindow')
    expect(item.apiKey).toMatchObject({ title: 'Key', 'x-order': 5 })
    expect(item.inputCodec?.['x-when']?.provider).toEqual([
      'realtime-sts',
      'openai-realtime',
      'xai-realtime',
      'stt-tts',
    ])
    expect(item.outputCodec).toMatchObject({ title: '输出编码', 'x-order': 7 })
    expect(item.voice).toMatchObject({ title: '音色', 'x-order': 8 })
  })

  it('listProviders returns public provider fields with model (address) labels', () => {
    expect(runAction('listProviders', {}, env).result?.providers).toEqual([
      {
        id: 'deepseek',
        provider: 'openai',
        baseUrl: 'https://api.deepseek.com/',
        defaultModel: 'deepseek-v4-flash',
        label: 'deepseek-v4-flash (https://api.deepseek.com/)',
      },
      {
        id: 'claude',
        provider: 'anthropic',
        baseUrl: 'https://a.test',
        defaultModel: 'opus',
        label: 'opus (https://a.test)',
      },
    ])
  })

  it('listProviders appends +1/+2 to labels when defaultModel repeats', () => {
    const dupEnv = {
      LLM_PROVIDERS: JSON.stringify([
        {
          id: 'a',
          provider: 'openai',
          baseUrl: 'https://a.test',
          defaultModel: 'gpt-4',
        },
        {
          id: 'b',
          provider: 'openai',
          baseUrl: 'https://b.test',
          defaultModel: 'gpt-4',
        },
        {
          id: 'c',
          provider: 'openai',
          baseUrl: 'https://c.test',
          defaultModel: 'gpt-4',
        },
        {
          id: 'd',
          provider: 'anthropic',
          baseUrl: 'https://d.test',
          defaultModel: 'opus',
        },
      ]),
    }
    expect(runAction('listProviders', {}, dupEnv).result?.providers).toEqual([
      {
        id: 'a',
        provider: 'openai',
        baseUrl: 'https://a.test',
        defaultModel: 'gpt-4',
        label: 'gpt-4 (https://a.test)',
      },
      {
        id: 'b',
        provider: 'openai',
        baseUrl: 'https://b.test',
        defaultModel: 'gpt-4',
        label: 'gpt-4+1 (https://b.test)',
      },
      {
        id: 'c',
        provider: 'openai',
        baseUrl: 'https://c.test',
        defaultModel: 'gpt-4',
        label: 'gpt-4+2 (https://c.test)',
      },
      {
        id: 'd',
        provider: 'anthropic',
        baseUrl: 'https://d.test',
        defaultModel: 'opus',
        label: 'opus (https://d.test)',
      },
    ])
  })

  it('syncModel writes LLM_* for chat providers', () => {
    expect(runAction('syncModel', { value: 'deepseek', item: { id: 'deepseek' } }, env).envPatch?.session).toEqual({
      LLM_PROVIDER_ID: 'deepseek',
      LLM_PROVIDER: 'openai',
      LLM_BASE_URL: 'https://api.deepseek.com',
      LLM_MODEL: 'deepseek-v4-flash',
      LLM_API_KEY: 'sk-test-"93b8\\x',
      LLM_AUTH_TOKEN: '',
      AGENTLOOP_CONTEXT_WINDOW: '1000000',
    })
  })

  it('syncModel writes the same LLM_* shape for realtime providers', () => {
    const realtimeEnv = {
      LLM_PROVIDERS: JSON.stringify([
        {
          id: 'omni',
          provider: 'realtime-sts',
          baseUrl: 'wss://v.example/v1/realtime/',
          defaultModel: 'qwen3-omni',
          apiKey: 'vk',
          inputCodec: 'pcm16@16k',
          outputCodec: 'pcm16@24k',
          voice: 'alloy',
        },
      ]),
    }
    expect(runAction('syncModel', { value: 'omni' }, realtimeEnv).envPatch?.session).toEqual({
      LLM_PROVIDER_ID: 'omni',
      LLM_PROVIDER: 'realtime-sts',
      LLM_BASE_URL: 'wss://v.example/v1/realtime',
      LLM_MODEL: 'qwen3-omni',
      LLM_API_KEY: 'vk',
      LLM_AUTH_TOKEN: '',
      AGENTLOOP_CONTEXT_WINDOW: '1000000',
    })
  })

  it('syncModel on turn.started re-reads the stored provider; empty session leaves model keys untouched', () => {
    expect(runAction('syncModel', {}, { ...env, LLM_PROVIDER_ID: 'claude' }).envPatch?.session).toEqual({
      LLM_PROVIDER_ID: 'claude',
      LLM_PROVIDER: 'anthropic',
      LLM_BASE_URL: 'https://a.test',
      LLM_MODEL: 'opus',
      LLM_API_KEY: '',
      LLM_AUTH_TOKEN: 'tok',
      AGENTLOOP_CONTEXT_WINDOW: '1000000',
    })
    expect(runAction('syncModel', {}, env)).toEqual({ v: 1, result: { provider: '' } })
  })

  it('syncModel clears LLM_* when the selection is cleared and fails on an unknown provider', () => {
    const cleared = runAction('syncModel', { value: '', item: null }, env).envPatch?.session || {}
    expect(Object.keys(cleared).sort()).toEqual(
      [
        'AGENTLOOP_CONTEXT_WINDOW',
        'LLM_API_KEY',
        'LLM_AUTH_TOKEN',
        'LLM_BASE_URL',
        'LLM_MODEL',
        'LLM_PROVIDER',
        'LLM_PROVIDER_ID',
      ],
    )
    expect(Object.values(cleared).every((v) => v === '')).toBe(true)
    expect(runAction('syncModel', { value: 'ghost' }, env).error?.message).toContain('ghost')
  })

  it('saveSettings writes the submitted values to the user layer', () => {
    const values = { LLM_PROVIDERS: providers }
    expect(runAction('saveSettings', { values }, {}).envPatch?.user).toEqual(values)
  })
})
