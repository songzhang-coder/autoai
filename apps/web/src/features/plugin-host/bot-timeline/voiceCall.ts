/**
 * Bot IM 通话：麦 → /ws/voice 上行；下行播 PCM16。
 * 采集重采样到会话 inputSampleRate（Qwen3-Omni 默认 16k）；轮次切分交给上游 server_vad。
 */
import { wsUrlForApi } from '../pluginBridge'

export type VoiceCallStatus = 'idle' | 'connecting' | 'live' | 'error'

export type VoiceCallHandle = {
  status: () => VoiceCallStatus
  handoffBusy: () => boolean
  stop: () => void
}

const TARGET_INPUT_HZ = 16000
/** 下行按上游 output 默认 24k 解释；播放时钟跟 AudioContext 实际速率对齐。 */
const OUTPUT_PCM_HZ = 24000

function pcm16FromFloat32(input: Float32Array): ArrayBuffer {
  const out = new Int16Array(input.length)
  for (let i = 0; i < input.length; i++) {
    const s = Math.max(-1, Math.min(1, input[i] ?? 0))
    out[i] = s < 0 ? s * 0x8000 : s * 0x7fff
  }
  return out.buffer
}

/** 线性重采样到目标采样率。 */
function resampleLinear(input: Float32Array<ArrayBuffer>, fromHz: number, toHz: number): Float32Array<ArrayBuffer> {
  if (!input.length || fromHz <= 0 || toHz <= 0 || fromHz === toHz) {
    return input
  }
  const outLen = Math.max(1, Math.round((input.length * toHz) / fromHz))
  const out = new Float32Array(outLen)
  const ratio = input.length / outLen
  for (let i = 0; i < outLen; i++) {
    const pos = i * ratio
    const i0 = Math.floor(pos)
    const i1 = Math.min(input.length - 1, i0 + 1)
    const t = pos - i0
    out[i] = (input[i0] ?? 0) * (1 - t) + (input[i1] ?? 0) * t
  }
  return out
}

/** 打开会话语音桥：16k PCM16 上行；server_vad 收尾；二进制下行按序播报。 */
export async function startVoiceCall(
  sessionId: string,
  onStatus: (status: VoiceCallStatus, detail?: string, handoffBusy?: boolean) => void,
): Promise<VoiceCallHandle> {
  const sid = String(sessionId || '').trim()
  if (!sid) throw new Error('sessionId required')

  let status: VoiceCallStatus = 'connecting'
  let handoffBusy = false
  const pushStatus = (next: VoiceCallStatus, detail = '') => {
    status = next
    onStatus(status, detail, handoffBusy)
  }
  pushStatus(status)

  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
    },
  })

  const AudioCtx =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext
  const captureCtx = new AudioCtx()
  const playCtx = new AudioCtx()
  await captureCtx.resume().catch(() => undefined)
  await playCtx.resume().catch(() => undefined)

  const source = captureCtx.createMediaStreamSource(stream)
  const processor = captureCtx.createScriptProcessor(4096, 1, 1)
  const mute = captureCtx.createGain()
  mute.gain.value = 0
  source.connect(processor)
  processor.connect(mute)
  mute.connect(captureCtx.destination)

  const path = `/ws/voice?sessionId=${encodeURIComponent(sid)}`
  const ws = new WebSocket(wsUrlForApi(path))
  ws.binaryType = 'arraybuffer'

  let stopped = false
  let inputHz = TARGET_INPUT_HZ
  let outputHz = OUTPUT_PCM_HZ
  /** 下行无缝排队：下一片 PCM 的 start 时间（AudioContext 时间轴）。 */
  let nextPlayAt = 0

  const stop = (next: VoiceCallStatus = 'idle', detail = '') => {
    if (stopped) return
    stopped = true
    handoffBusy = false
    pushStatus(next, detail)
    try {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'voice.close' }))
      }
    } catch {
      /* ignore */
    }
    try {
      ws.close()
    } catch {
      /* ignore */
    }
    processor.disconnect()
    source.disconnect()
    void captureCtx.close()
    void playCtx.close()
    for (const track of stream.getTracks()) track.stop()
  }

  processor.onaudioprocess = (ev) => {
    if (stopped || ws.readyState !== WebSocket.OPEN) return
    const input = ev.inputBuffer.getChannelData(0)
    const fromHz = captureCtx.sampleRate || 48000
    const resampled = resampleLinear(input, fromHz, inputHz)
    ws.send(pcm16FromFloat32(resampled))
  }

  const playPcm16 = (buf: ArrayBuffer) => {
    if (!buf.byteLength) return
    void playCtx.resume().catch(() => undefined)
    const samples = new Int16Array(buf.byteLength / 2)
    // 拷一份，避免 WS 缓冲被复用。
    samples.set(new Int16Array(buf, 0, samples.length))
    const srcRate = outputHz > 0 ? outputHz : OUTPUT_PCM_HZ
    const playRate = playCtx.sampleRate || srcRate
    const floatsSrc = new Float32Array(samples.length)
    for (let i = 0; i < samples.length; i++) {
      floatsSrc[i] = (samples[i] ?? 0) / 0x8000
    }
    const floats = resampleLinear(floatsSrc, srcRate, playRate)
    if (!floats.length) return
    const audioBuf = playCtx.createBuffer(1, floats.length, playRate)
    audioBuf.copyToChannel(floats, 0)
    const node = playCtx.createBufferSource()
    node.buffer = audioBuf
    node.connect(playCtx.destination)
    const now = playCtx.currentTime
    // 欠载从 now 接上；积压超过 0.75s 则丢延迟，避免越播越滞后直至「后半段不正常」。
    if (nextPlayAt < now - 0.02) nextPlayAt = now
    if (nextPlayAt > now + 0.75) nextPlayAt = now + 0.03
    const startAt = Math.max(now + 0.01, nextPlayAt)
    node.start(startAt)
    nextPlayAt = startAt + audioBuf.duration
  }

  ws.onopen = () => {
    if (stopped) return
    pushStatus('connecting', '接通上游…')
  }
  ws.onerror = () => {
    if (stopped) return
    stop('error', '语音连接失败')
  }
  ws.onclose = (ev) => {
    if (stopped) return
    const reason = String(ev.reason || '').trim()
    if (reason) {
      stop('error', reason)
      return
    }
    stop('idle')
  }
  ws.onmessage = (ev) => {
    if (typeof ev.data === 'string') {
      try {
        const msg = JSON.parse(ev.data) as {
          type?: string
          message?: string
          data?: {
            inputCodec?: string
            inputSampleRate?: number
            outputCodec?: string
            outputSampleRate?: number
          }
        }
        if (msg.type === 'voice.ready') {
          pushStatus('live')
          const inRate = Number(msg.data?.inputSampleRate)
          if (Number.isFinite(inRate) && inRate > 0) inputHz = inRate
          const outRate = Number(msg.data?.outputSampleRate)
          if (Number.isFinite(outRate) && outRate > 0) outputHz = outRate
          const inCodec = String(msg.data?.inputCodec || '')
          const mIn = /@(\d+)\s*k/i.exec(inCodec)
          if (mIn) inputHz = Number(mIn[1]) * 1000
          const outCodec = String(msg.data?.outputCodec || '')
          const mOut = /@(\d+)\s*k/i.exec(outCodec)
          if (mOut) outputHz = Number(mOut[1]) * 1000
          return
        }
        if (msg.type === 'voice.error') {
          const detail = String(msg.message || '上游语音错误').trim()
          // 交接类软错误不挂断通话。
          if (/交给 Bot|可交接|ask_bot/.test(detail)) {
            pushStatus(status, detail)
            return
          }
          stop('error', detail)
          return
        }
        if (msg.type === 'voice.handoff.started') {
          handoffBusy = true
          pushStatus('live', 'Bot 处理中…')
          return
        }
        if (msg.type === 'voice.handoff.progress') {
          if (handoffBusy) pushStatus('live', 'Bot 处理中…')
          return
        }
        if (msg.type === 'voice.handoff.ended') {
          handoffBusy = false
          pushStatus('live', '')
          return
        }
      } catch {
        /* ignore */
      }
      return
    }
    playPcm16(ev.data as ArrayBuffer)
  }

  return {
    status: () => status,
    handoffBusy: () => handoffBusy,
    stop: () => stop('idle'),
  }
}
