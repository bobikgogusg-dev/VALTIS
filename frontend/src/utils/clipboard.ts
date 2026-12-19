import { pushToast } from '../stores/useToastStore'

/**
 * Copies text to clipboard using navigator.clipboard with document.execCommand fallback,
 * and shows a concise silent toast ("Скопировано" / error message).
 */
export async function copyWithToast(text: string, label?: string): Promise<boolean> {
  const payload = String(text ?? '')
  if (!payload) {
    pushToast({ kind: 'warn', message: 'Нечего копировать' })
    return false
  }

  let copied = false
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(payload)
      copied = true
    }
  } catch {
    copied = false
  }

  if (!copied) {
    try {
      const ta = document.createElement('textarea')
      ta.value = payload
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      ta.style.left = '-9999px'
      document.body.appendChild(ta)
      ta.focus()
      ta.select()
      copied = document.execCommand('copy')
      document.body.removeChild(ta)
    } catch {
      copied = false
    }
  }

  if (copied) {
    pushToast({
      kind: 'copy',
      message: label ? `Скопировано: ${label}` : 'Скопировано в буфер',
      durationMs: 2000,
    })
    return true
  }

  pushToast({
    kind: 'error',
    message: 'Не удалось скопировать, выделите вручную',
    durationMs: 5000,
  })
  return false
}
