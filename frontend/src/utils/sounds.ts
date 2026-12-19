// Embedded lightweight PCM WAV clips generated once into Blob/data URLs (zero OS audio synth dependency).
// Default OFF per V4.11; played strictly when user enables sound effects in Advanced -> Уведомления.

export type SoundKind = 'connect' | 'connected' | 'error'

let soundEnabled = false

export function setSoundEffectsEnabled(enabled: boolean): void {
  soundEnabled = Boolean(enabled)
}

export function isSoundEffectsEnabled(): boolean {
  return soundEnabled
}

function buildPcmWavDataUrl(notes: { freq: number; ms: number; amp: number }[]): string {
  const sampleRate = 16000
  let totalSamples = 0
  for (const n of notes) {
    totalSamples += Math.max(1, Math.floor((sampleRate * n.ms) / 1000))
  }
  const dataBytes = totalSamples * 2
  const buf = new ArrayBuffer(44 + dataBytes)
  const view = new DataView(buf)

  const writeStr = (off: number, s: string) => {
    for (let i = 0; i < s.length; i++) view.setUint8(off + i, s.charCodeAt(i))
  }

  writeStr(0, 'RIFF')
  view.setUint32(4, 36 + dataBytes, true)
  writeStr(8, 'WAVE')
  writeStr(12, 'fmt ')
  view.setUint32(16, 16, true) // PCM chunk size
  view.setUint16(20, 1, true) // PCM format
  view.setUint16(22, 1, true) // mono
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  writeStr(36, 'data')
  view.setUint32(40, dataBytes, true)

  let offset = 44
  for (const note of notes) {
    const count = Math.max(1, Math.floor((sampleRate * note.ms) / 1000))
    const attack = Math.min(80, Math.floor(count * 0.15))
    const release = Math.min(260, Math.floor(count * 0.45))
    for (let i = 0; i < count; i++) {
      let env = 1
      if (i < attack) env = i / Math.max(1, attack)
      else if (i > count - release) env = (count - i) / Math.max(1, release)
      const t = i / sampleRate
      const val = Math.sin(2 * Math.PI * note.freq * t) * note.amp * env
      const pcm = Math.max(-32767, Math.min(32767, Math.round(val * 32767)))
      view.setInt16(offset, pcm, true)
      offset += 2
    }
  }

  const bytes = new Uint8Array(buf)
  let bin = ''
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i])
  return `data:audio/wav;base64,${btoa(bin)}`
}

const wavCache: Partial<Record<SoundKind, string>> = {}

function getWav(kind: SoundKind): string {
  if (wavCache[kind]) return wavCache[kind]!
  let url = ''
  if (kind === 'connect') {
    url = buildPcmWavDataUrl([{ freq: 620, ms: 42, amp: 0.14 }])
  } else if (kind === 'connected') {
    url = buildPcmWavDataUrl([
      { freq: 587.33, ms: 65, amp: 0.14 },
      { freq: 880, ms: 105, amp: 0.16 },
    ])
  } else {
    url = buildPcmWavDataUrl([
      { freq: 290, ms: 75, amp: 0.16 },
      { freq: 220, ms: 95, amp: 0.14 },
    ])
  }
  wavCache[kind] = url
  return url
}

export function playSoundEffect(kind: SoundKind, force = false): void {
  if (!force && !soundEnabled) return
  try {
    const audio = new Audio(getWav(kind))
    audio.volume = 0.5
    void audio.play().catch(() => {})
  } catch {
    // Ignore autoplay or headless WebView restrictions
  }
}
