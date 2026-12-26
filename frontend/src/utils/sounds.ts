// Lightweight PCM WAV presets + optional user-uploaded audio files (.wav/.mp3/.ogg <= 2 MB)
// stored safely by the Go backend in <storageDir>/sounds/.
// Default OFF; played strictly when SoundEffects is enabled and DND is off (or force=true for settings preview).

import { GetCustomSoundDataURL } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { NotificationSettings } from '../../wailsjs/valtis-next/backend/core/models'

export type SoundKind = 'connect' | 'connected' | 'disconnect' | 'error' | 'subscription' | 'degradation'
export type SoundPreset = 'minimal' | 'soft' | 'tech' | 'classic' | 'silent'

interface NoteSpec {
  freq: number
  ms: number
  amp: number
}

let soundEnabled = false
let dndEnabled = false
let activePreset: SoundPreset = 'minimal'
let activeVolume = 0.75
let customSoundMap: Record<string, string> = {}
const eventRevisions: Partial<Record<SoundKind, number>> = {}
const customDataUrlCache: Partial<Record<SoundKind, { rev: number; url: string }>> = {}
const wavCache = new Map<string, string>()
const activeAudios = new Set<HTMLAudioElement>()
let previewAudio: HTMLAudioElement | null = null
let playbackGen = 0

export function stopAllSounds(): void {
  playbackGen++
  if (previewAudio) {
    try {
      previewAudio.pause()
      previewAudio.currentTime = 0
    } catch {}
    previewAudio = null
  }
  for (const a of activeAudios) {
    try {
      a.pause()
      a.currentTime = 0
    } catch {}
  }
  activeAudios.clear()
}

function bumpRevision(kind: SoundKind): number {
  const next = (eventRevisions[kind] || 0) + 1
  eventRevisions[kind] = next
  delete customDataUrlCache[kind]
  return next
}

export function setSoundEffectsEnabled(enabled: boolean): void {
  soundEnabled = Boolean(enabled)
  if (!soundEnabled) stopAllSounds()
}

export function isSoundEffectsEnabled(): boolean {
  return soundEnabled
}

export function syncSoundSettings(cfg?: NotificationSettings | null): void {
  if (!cfg) return
  soundEnabled = Boolean(cfg.soundEffects)
  dndEnabled = Boolean(cfg.doNotDisturb)
  if (!soundEnabled || dndEnabled) {
    stopAllSounds()
  }
  const p = (cfg.soundPreset || 'minimal').toLowerCase()
  activePreset =
    p === 'soft' || p === 'tech' || p === 'classic' || p === 'silent' ? (p as SoundPreset) : 'minimal'
  const vol = typeof cfg.soundVolume === 'number' ? cfg.soundVolume : 75
  activeVolume = Math.max(0, Math.min(1, vol / 100))

  const nextMap: Record<string, string> = {}
  if (cfg.customSounds) {
    for (const [k, v] of Object.entries(cfg.customSounds)) {
      if (typeof v === 'string' && v) nextMap[k] = v
    }
  }
  const allKeys = new Set([...Object.keys(customSoundMap), ...Object.keys(nextMap)])
  for (const k of allKeys) {
    if (customSoundMap[k] !== nextMap[k]) {
      bumpRevision(k as SoundKind)
    }
  }
  customSoundMap = nextMap
}

export function invalidateCustomSoundCache(kind?: SoundKind): void {
  if (kind) {
    bumpRevision(kind)
    return
  }
  for (const k of ['connect', 'connected', 'disconnect', 'error', 'subscription', 'degradation'] as SoundKind[]) {
    bumpRevision(k)
  }
}

function buildPcmWavDataUrl(notes: NoteSpec[]): string {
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
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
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

function notesForPreset(preset: SoundPreset, kind: SoundKind): NoteSpec[] {
  if (preset === 'silent') return []
  switch (preset) {
    case 'soft':
      switch (kind) {
        case 'connect':
          return [{ freq: 440, ms: 50, amp: 0.12 }]
        case 'connected':
          return [
            { freq: 440, ms: 75, amp: 0.12 },
            { freq: 554.37, ms: 120, amp: 0.14 },
          ]
        case 'disconnect':
          return [
            { freq: 493.88, ms: 65, amp: 0.11 },
            { freq: 392, ms: 90, amp: 0.1 },
          ]
        case 'subscription':
          return [{ freq: 523.25, ms: 85, amp: 0.12 }]
        case 'degradation':
          return [
            { freq: 370, ms: 70, amp: 0.12 },
            { freq: 330, ms: 85, amp: 0.11 },
          ]
        default:
          return [
            { freq: 260, ms: 80, amp: 0.13 },
            { freq: 210, ms: 100, amp: 0.11 },
          ]
      }
    case 'tech':
      switch (kind) {
        case 'connect':
          return [{ freq: 880, ms: 35, amp: 0.15 }]
        case 'connected':
          return [
            { freq: 740, ms: 45, amp: 0.14 },
            { freq: 1108.73, ms: 70, amp: 0.16 },
            { freq: 1480, ms: 85, amp: 0.14 },
          ]
        case 'disconnect':
          return [
            { freq: 880, ms: 45, amp: 0.13 },
            { freq: 440, ms: 75, amp: 0.13 },
          ]
        case 'subscription':
          return [
            { freq: 987.77, ms: 45, amp: 0.14 },
            { freq: 1318.51, ms: 65, amp: 0.14 },
          ]
        case 'degradation':
          return [
            { freq: 520, ms: 55, amp: 0.14 },
            { freq: 390, ms: 65, amp: 0.14 },
          ]
        default:
          return [
            { freq: 310, ms: 60, amp: 0.16 },
            { freq: 230, ms: 85, amp: 0.16 },
          ]
      }
    case 'classic':
      switch (kind) {
        case 'connect':
          return [{ freq: 523.25, ms: 55, amp: 0.15 }]
        case 'connected':
          return [
            { freq: 523.25, ms: 70, amp: 0.15 },
            { freq: 659.25, ms: 70, amp: 0.15 },
            { freq: 783.99, ms: 110, amp: 0.17 },
          ]
        case 'disconnect':
          return [
            { freq: 659.25, ms: 70, amp: 0.14 },
            { freq: 523.25, ms: 100, amp: 0.13 },
          ]
        case 'subscription':
          return [
            { freq: 659.25, ms: 60, amp: 0.14 },
            { freq: 880, ms: 90, amp: 0.15 },
          ]
        case 'degradation':
          return [
            { freq: 440, ms: 80, amp: 0.15 },
            { freq: 349.23, ms: 90, amp: 0.14 },
          ]
        default:
          return [
            { freq: 329.63, ms: 85, amp: 0.16 },
            { freq: 246.94, ms: 110, amp: 0.15 },
          ]
      }
    default: // minimal
      switch (kind) {
        case 'connect':
          return [{ freq: 620, ms: 42, amp: 0.14 }]
        case 'connected':
          return [
            { freq: 587.33, ms: 65, amp: 0.14 },
            { freq: 880, ms: 105, amp: 0.16 },
          ]
        case 'disconnect':
          return [
            { freq: 520, ms: 55, amp: 0.13 },
            { freq: 390, ms: 80, amp: 0.12 },
          ]
        case 'subscription':
          return [{ freq: 740, ms: 70, amp: 0.13 }]
        case 'degradation':
          return [
            { freq: 420, ms: 65, amp: 0.14 },
            { freq: 340, ms: 80, amp: 0.13 },
          ]
        default:
          return [
            { freq: 290, ms: 75, amp: 0.16 },
            { freq: 220, ms: 95, amp: 0.14 },
          ]
      }
  }
}

function getPresetWav(preset: SoundPreset, kind: SoundKind): string {
  const key = `${preset}:${kind}`
  const existing = wavCache.get(key)
  if (existing) return existing
  const notes = notesForPreset(preset, kind)
  if (notes.length === 0) return ''
  const url = buildPcmWavDataUrl(notes)
  wavCache.set(key, url)
  return url
}

function playAudioUrl(dataUrl: string, isPreview: boolean, volumeOverride?: number): void {
  if (!dataUrl) return
  const vol = Math.max(0, Math.min(1, volumeOverride ?? activeVolume))
  if (vol <= 0) return
  try {
    if (isPreview && previewAudio) {
      try {
        previewAudio.pause()
        previewAudio.currentTime = 0
      } catch {}
      activeAudios.delete(previewAudio)
      previewAudio = null
    }
    // Enforce strict max concurrency (2 overlapping sounds) to prevent audio storms
    while (activeAudios.size >= 2) {
      const oldest = activeAudios.values().next().value
      if (!oldest) break
      try {
        oldest.pause()
        oldest.currentTime = 0
      } catch {}
      activeAudios.delete(oldest)
    }

    const audio = new Audio(dataUrl)
    audio.volume = vol
    const cleanup = () => {
      activeAudios.delete(audio)
      if (previewAudio === audio) previewAudio = null
    }
    audio.addEventListener('ended', cleanup, { once: true })
    audio.addEventListener('error', cleanup, { once: true })
    activeAudios.add(audio)
    if (isPreview) previewAudio = audio
    void audio.play().catch(cleanup)
  } catch {
    // Ignore autoplay or headless WebView restrictions
  }
}

export function playSoundEffect(kind: SoundKind, force = false, presetOverride?: SoundPreset): void {
  if (dndEnabled && !force) return
  if (!force && !soundEnabled) return
  const expectedPlayGen = playbackGen
  const hasCustom = Boolean(customSoundMap[kind]) && !presetOverride
  if (hasCustom) {
    const expectedRev = eventRevisions[kind] || 0
    const cached = customDataUrlCache[kind]
    if (cached && cached.rev === expectedRev) {
      playAudioUrl(cached.url, force)
      return
    }
    void GetCustomSoundDataURL(kind)
      .then((dataUrl) => {
        if (playbackGen !== expectedPlayGen || (eventRevisions[kind] || 0) !== expectedRev) return
        if (!force && (!soundEnabled || dndEnabled)) return
        if (dataUrl) {
          customDataUrlCache[kind] = { rev: expectedRev, url: dataUrl }
          playAudioUrl(dataUrl, force)
        } else {
          playAudioUrl(getPresetWav(presetOverride || activePreset, kind), force)
        }
      })
      .catch(() => {
        if (playbackGen !== expectedPlayGen || (eventRevisions[kind] || 0) !== expectedRev) return
        if (!force && (!soundEnabled || dndEnabled)) return
        playAudioUrl(getPresetWav(presetOverride || activePreset, kind), force)
      })
    return
  }
  playAudioUrl(getPresetWav(presetOverride || activePreset, kind), force)
}
