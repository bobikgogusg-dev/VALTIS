/**
 * 15 Infinite-Resolution Studio Procedural Wallpapers (crisp up to 8K 7680x4320).
 * Rendered ONCE on demand to an HTMLCanvasElement at native DPR (capped cleanly for GPU budget).
 * 0 RAF/s in idle, 0 KB bundled raster weight, strictly anti-slop dark-mode luminance.
 */

function mulberry32(seed: number) {
  let a = seed >>> 0
  return () => {
    a |= 0
    a = (a + 0x6d2b79f5) | 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

function fillBaseGradient(
  ctx: CanvasRenderingContext2D,
  w: number,
  h: number,
  c0: string,
  c1: string,
  c2?: string,
  angleDeg = 155,
) {
  const rad = (angleDeg * Math.PI) / 180
  const dx = Math.cos(rad) * w * 0.6
  const dy = Math.sin(rad) * h * 0.6
  const g = ctx.createLinearGradient(w * 0.5 - dx, h * 0.5 - dy, w * 0.5 + dx, h * 0.5 + dy)
  g.addColorStop(0, c0)
  if (c2) {
    g.addColorStop(0.52, c1)
    g.addColorStop(1, c2)
  } else {
    g.addColorStop(1, c1)
  }
  ctx.fillStyle = g
  ctx.fillRect(0, 0, w, h)
}

function addSoftRadial(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number,
  r: number,
  innerColor: string,
  outerColor = 'rgba(0,0,0,0)',
) {
  const g = ctx.createRadialGradient(cx, cy, 0, cx, cy, r)
  g.addColorStop(0, innerColor)
  g.addColorStop(1, outerColor)
  ctx.fillStyle = g
  ctx.fillRect(0, 0, ctx.canvas.width, ctx.canvas.height)
}

function drawVignette(ctx: CanvasRenderingContext2D, w: number, h: number, strength = 0.45) {
  const g = ctx.createRadialGradient(w * 0.62, h * 0.44, Math.min(w, h) * 0.12, w * 0.5, h * 0.5, Math.max(w, h) * 0.78)
  g.addColorStop(0, 'rgba(0,0,0,0)')
  g.addColorStop(1, `rgba(2,4,8,${strength})`)
  ctx.fillStyle = g
  ctx.fillRect(0, 0, w, h)
}

export function isProceduralWallpaper(id: string): boolean {
  return Boolean(id && id.startsWith('proc-'))
}

export function renderProceduralWallpaper(
  canvas: HTMLCanvasElement,
  id: string,
  cssW: number,
  cssH: number,
  maxDpr = 2,
): void {
  const dpr = Math.min(window.devicePixelRatio || 1, maxDpr)
  const w = Math.max(1, Math.round(cssW * dpr))
  const h = Math.max(1, Math.round(cssH * dpr))
  if (canvas.width !== w || canvas.height !== h) {
    canvas.width = w
    canvas.height = h
  }
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.save()
  ctx.setTransform(1, 0, 0, 1, 0, 0)

  const scale = Math.min(w, h) / 900

  switch (id) {
    case 'proc-obsidian-topo': {
      fillBaseGradient(ctx, w, h, '#060A10', '#0B121D', '#070B11', 145)
      addSoftRadial(ctx, w * 0.72, h * 0.36, w * 0.52, 'rgba(6, 182, 212, 0.13)')
      const lines = 26
      for (let i = 0; i < lines; i++) {
        const major = i % 5 === 0
        ctx.beginPath()
        const baseY = (h * (i + 0.5)) / lines
        for (let x = 0; x <= w; x += Math.max(6, Math.round(w / 140))) {
          const nx = x / w
          const ny = i / lines
          const elev =
            Math.sin(nx * 5.2 + ny * 2.4) * 34 * scale +
            Math.cos(nx * 9.8 - ny * 4.1) * 16 * scale +
            Math.sin((nx - 0.7) * 7.5) * Math.cos((ny - 0.36) * 5.2) * 48 * scale
          const py = baseY + elev
          if (x === 0) ctx.moveTo(x, py)
          else ctx.lineTo(x, py)
        }
        ctx.strokeStyle = major ? 'rgba(99, 230, 234, 0.24)' : 'rgba(148, 163, 184, 0.085)'
        ctx.lineWidth = (major ? 1.35 : 0.75) * Math.max(1, dpr * 0.75)
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.42)
      break
    }

    case 'proc-titanium-silk': {
      fillBaseGradient(ctx, w, h, '#080B10', '#111822', '#06080C', 130)
      for (let i = 0; i < 11; i++) {
        const t = i / 10
        ctx.beginPath()
        ctx.moveTo(0, h)
        for (let x = 0; x <= w; x += Math.max(8, Math.round(w / 120))) {
          const nx = x / w
          const y =
            h * (0.24 + t * 0.66) +
            Math.sin(nx * 4.2 + i * 0.75) * h * 0.085 +
            Math.cos(nx * 8.4 - i * 0.45) * h * 0.028
          ctx.lineTo(x, y)
        }
        ctx.lineTo(w, h)
        ctx.closePath()
        const g = ctx.createLinearGradient(0, h * (0.18 + t * 0.5), w, h * (0.35 + t * 0.55))
        g.addColorStop(0, 'rgba(15, 23, 34, 0.35)')
        g.addColorStop(0.55, `rgba(148, 184, 210, ${(0.045 + t * 0.035).toFixed(3)})`)
        g.addColorStop(1, 'rgba(10, 14, 22, 0.45)')
        ctx.fillStyle = g
        ctx.fill()
        ctx.strokeStyle = `rgba(203, 224, 240, ${(0.06 + (1 - t) * 0.08).toFixed(3)})`
        ctx.lineWidth = 1.0 * dpr
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.46)
      break
    }

    case 'proc-nordic-mesh': {
      fillBaseGradient(ctx, w, h, '#040910', '#07141A', '#04080E', 140)
      addSoftRadial(ctx, w * 0.72, h * 0.24, w * 0.55, 'rgba(16, 185, 129, 0.20)')
      addSoftRadial(ctx, w * 0.56, h * 0.48, w * 0.48, 'rgba(6, 182, 212, 0.16)')
      addSoftRadial(ctx, w * 0.22, h * 0.76, w * 0.45, 'rgba(30, 64, 175, 0.14)')
      // Subtle curtain ribbons
      for (let k = 0; k < 5; k++) {
        ctx.beginPath()
        for (let x = 0; x <= w; x += Math.max(8, Math.round(w / 100))) {
          const nx = x / w
          const y = h * (0.18 + k * 0.08) + Math.sin(nx * 3.8 + k * 1.1) * h * 0.075
          if (x === 0) ctx.moveTo(x, y)
          else ctx.lineTo(x, y)
        }
        ctx.strokeStyle = `rgba(101, 232, 182, ${(0.12 - k * 0.018).toFixed(3)})`
        ctx.lineWidth = (18 - k * 2.5) * scale * dpr
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.44)
      break
    }

    case 'proc-carbon-weave': {
      fillBaseGradient(ctx, w, h, '#07090B', '#0E1216', '#06080A', 135)
      const step = Math.max(18, Math.round(28 * scale * dpr))
      ctx.strokeStyle = 'rgba(255, 255, 255, 0.032)'
      ctx.lineWidth = Math.max(1, 0.8 * dpr)
      ctx.beginPath()
      for (let x = -h; x < w + h; x += step) {
        ctx.moveTo(x, 0)
        ctx.lineTo(x + h, h)
        ctx.moveTo(x + h, 0)
        ctx.lineTo(x, h)
      }
      ctx.stroke()
      addSoftRadial(ctx, w * 0.74, h * 0.34, w * 0.5, 'rgba(99, 230, 234, 0.11)')
      addSoftRadial(ctx, w * 0.25, h * 0.82, w * 0.4, 'rgba(148, 163, 184, 0.06)')
      drawVignette(ctx, w, h, 0.52)
      break
    }

    case 'proc-deep-starfield': {
      fillBaseGradient(ctx, w, h, '#02040A', '#060B18', '#020408', 165)
      // Faint diagonal galactic dust band
      ctx.save()
      ctx.translate(w * 0.56, h * 0.45)
      ctx.rotate(-0.42)
      addSoftRadial(ctx, 0, 0, w * 0.45, 'rgba(56, 189, 248, 0.09)')
      ctx.restore()
      const rng = mulberry32(42071)
      const count = Math.min(900, Math.round((w * h) / 3800))
      for (let i = 0; i < count; i++) {
        const x = rng() * w
        const y = rng() * h
        const p = Math.pow(rng(), 4.5)
        const r = (0.45 + p * 2.1) * Math.max(0.8, dpr * 0.65)
        const temp = rng()
        const alpha = 0.18 + p * 0.76
        ctx.fillStyle =
          temp < 0.35
            ? `rgba(186, 230, 253, ${alpha.toFixed(2)})`
            : temp < 0.75
              ? `rgba(241, 245, 249, ${alpha.toFixed(2)})`
              : `rgba(254, 215, 170, ${alpha.toFixed(2)})`
        ctx.beginPath()
        ctx.arc(x, y, r, 0, Math.PI * 2)
        ctx.fill()
      }
      drawVignette(ctx, w, h, 0.38)
      break
    }

    case 'proc-horizon-waves': {
      fillBaseGradient(ctx, w, h, '#050A14', '#0B1829', '#050912', 180)
      addSoftRadial(ctx, w * 0.68, h * 0.32, w * 0.35, 'rgba(125, 211, 252, 0.14)')
      const layers = 9
      for (let i = 0; i < layers; i++) {
        const t = i / (layers - 1)
        ctx.beginPath()
        ctx.moveTo(0, h)
        for (let x = 0; x <= w; x += Math.max(6, Math.round(w / 140))) {
          const nx = x / w
          const base = h * (0.44 + t * 0.46)
          const wave =
            Math.sin(nx * (4.5 + i * 0.9) + i * 1.3) * (14 + t * 12) * scale +
            Math.cos(nx * (9.0 + i) - i * 0.7) * 5 * scale
          ctx.lineTo(x, base + wave)
        }
        ctx.lineTo(w, h)
        ctx.closePath()
        const shade = Math.round(12 + (1 - t) * 16)
        ctx.fillStyle = `rgb(${Math.round(shade * 0.45)}, ${Math.round(shade * 0.85)}, ${Math.round(shade * 1.35)})`
        ctx.fill()
        ctx.strokeStyle = `rgba(125, 211, 252, ${(0.07 + (1 - t) * 0.11).toFixed(3)})`
        ctx.lineWidth = 0.9 * dpr
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.42)
      break
    }

    case 'proc-glacial-facets': {
      fillBaseGradient(ctx, w, h, '#050A14', '#0A1526', '#040811', 140)
      const rng = mulberry32(9182)
      const cols = 10
      const rows = 6
      const pts: Array<[number, number]> = []
      for (let r = 0; r <= rows; r++) {
        for (let c = 0; c <= cols; c++) {
          const jx = c === 0 || c === cols ? 0 : (rng() - 0.5) * (w / cols) * 0.65
          const jy = r === 0 || r === rows ? 0 : (rng() - 0.5) * (h / rows) * 0.65
          pts.push([(c * w) / cols + jx, (r * h) / rows + jy])
        }
      }
      const stride = cols + 1
      for (let r = 0; r < rows; r++) {
        for (let c = 0; c < cols; c++) {
          const p00 = pts[r * stride + c]
          const p10 = pts[r * stride + c + 1]
          const p01 = pts[(r + 1) * stride + c]
          const p11 = pts[(r + 1) * stride + c + 1]
          const tris = [
            [p00, p10, p11],
            [p00, p11, p01],
          ]
          for (const tri of tris) {
            const cx = (tri[0][0] + tri[1][0] + tri[2][0]) / 3 / w
            const cy = (tri[0][1] + tri[1][1] + tri[2][1]) / 3 / h
            const dist = Math.hypot(cx - 0.72, cy - 0.34)
            const lum = Math.max(0, 1 - dist * 1.25) * 0.14 + rng() * 0.045
            ctx.beginPath()
            ctx.moveTo(tri[0][0], tri[0][1])
            ctx.lineTo(tri[1][0], tri[1][1])
            ctx.lineTo(tri[2][0], tri[2][1])
            ctx.closePath()
            ctx.fillStyle = `rgba(${Math.round(35 + lum * 180)}, ${Math.round(85 + lum * 280)}, ${Math.round(135 + lum * 310)}, ${(0.12 + lum * 0.9).toFixed(3)})`
            ctx.fill()
            ctx.strokeStyle = `rgba(118, 217, 255, ${(0.04 + lum * 0.42).toFixed(3)})`
            ctx.lineWidth = 0.75 * dpr
            ctx.stroke()
          }
        }
      }
      drawVignette(ctx, w, h, 0.48)
      break
    }

    case 'proc-emerald-canopy': {
      fillBaseGradient(ctx, w, h, '#040C0A', '#0A1E19', '#040A08', 175)
      addSoftRadial(ctx, w * 0.66, h * 0.28, w * 0.48, 'rgba(52, 211, 153, 0.15)')
      const ridges = 6
      for (let i = 0; i < ridges; i++) {
        const t = i / (ridges - 1)
        ctx.beginPath()
        ctx.moveTo(0, h)
        for (let x = 0; x <= w; x += Math.max(5, Math.round(w / 180))) {
          const nx = x / w
          const y =
            h * (0.36 + t * 0.46) -
            Math.abs(Math.sin(nx * (2.8 + i * 0.85) + i * 2.1)) * h * (0.14 - t * 0.05) -
            Math.cos(nx * (7.2 + i * 1.4)) * h * 0.025
          ctx.lineTo(x, y)
        }
        ctx.lineTo(w, h)
        ctx.closePath()
        const g = ctx.createLinearGradient(0, h * (0.28 + t * 0.4), 0, h)
        const cTop = Math.round(28 - t * 18)
        g.addColorStop(0, `rgb(${Math.round(cTop * 0.45)}, ${Math.round(cTop * 1.35)}, ${Math.round(cTop * 1.05)})`)
        g.addColorStop(1, '#030806')
        ctx.fillStyle = g
        ctx.fill()
      }
      drawVignette(ctx, w, h, 0.42)
      break
    }

    case 'proc-amber-dune-lines': {
      fillBaseGradient(ctx, w, h, '#0B0908', '#15100D', '#070606', 150)
      addSoftRadial(ctx, w * 0.72, h * 0.38, w * 0.48, 'rgba(245, 158, 11, 0.14)')
      for (let i = 0; i < 22; i++) {
        const t = i / 21
        ctx.beginPath()
        for (let x = 0; x <= w; x += Math.max(6, Math.round(w / 140))) {
          const nx = x / w
          const y =
            h * (0.12 + t * 0.82) +
            Math.sin(nx * 3.6 + t * 2.6) * h * 0.095 +
            Math.cos(nx * 6.8 - t * 1.8) * h * 0.025
          if (x === 0) ctx.moveTo(x, y)
          else ctx.lineTo(x, y)
        }
        const major = i % 4 === 0
        ctx.strokeStyle = major ? 'rgba(253, 186, 116, 0.25)' : 'rgba(217, 119, 6, 0.09)'
        ctx.lineWidth = (major ? 1.4 : 0.8) * dpr
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.48)
      break
    }

    case 'proc-isometric-monoliths': {
      fillBaseGradient(ctx, w, h, '#06090F', '#0D1420', '#05070C', 135)
      addSoftRadial(ctx, w * 0.72, h * 0.34, w * 0.5, 'rgba(147, 197, 253, 0.12)')
      const rng = mulberry32(3031)
      const cols = 14
      const rows = 9
      const dx = (w * 1.15) / cols
      const dy = (h * 0.65) / rows
      for (let r = 0; r < rows; r++) {
        for (let c = 0; c < cols; c++) {
          const cx = (c - 0.5) * dx + (r % 2 === 0 ? 0 : dx * 0.5)
          const cy = h * 0.24 + r * dy
          const bh = (18 + rng() * 95) * scale * dpr
          const bw = dx * 0.46
          const bd = dy * 0.48
          // Top face
          ctx.beginPath()
          ctx.moveTo(cx, cy - bh - bd)
          ctx.lineTo(cx + bw, cy - bh)
          ctx.lineTo(cx, cy - bh + bd)
          ctx.lineTo(cx - bw, cy - bh)
          ctx.closePath()
          const hi = Math.max(0, 1 - Math.hypot(cx / w - 0.72, cy / h - 0.36) * 1.5)
          ctx.fillStyle = `rgba(${Math.round(30 + hi * 55)}, ${Math.round(44 + hi * 75)}, ${Math.round(64 + hi * 95)}, 0.42)`
          ctx.fill()
          ctx.strokeStyle = `rgba(148, 197, 255, ${(0.06 + hi * 0.22).toFixed(3)})`
          ctx.lineWidth = 0.75 * dpr
          ctx.stroke()
          // Left face
          ctx.beginPath()
          ctx.moveTo(cx - bw, cy - bh)
          ctx.lineTo(cx, cy - bh + bd)
          ctx.lineTo(cx, cy + bd * 2.5)
          ctx.lineTo(cx - bw, cy + bd * 1.5)
          ctx.closePath()
          ctx.fillStyle = 'rgba(8, 12, 20, 0.68)'
          ctx.fill()
          // Right face
          ctx.beginPath()
          ctx.moveTo(cx + bw, cy - bh)
          ctx.lineTo(cx, cy - bh + bd)
          ctx.lineTo(cx, cy + bd * 2.5)
          ctx.lineTo(cx + bw, cy + bd * 1.5)
          ctx.closePath()
          ctx.fillStyle = 'rgba(15, 23, 36, 0.58)'
          ctx.fill()
        }
      }
      drawVignette(ctx, w, h, 0.48)
      break
    }

    case 'proc-solar-rings': {
      fillBaseGradient(ctx, w, h, '#040710', '#0A1224', '#03060C', 145)
      const cx = w * 0.68
      const cy = h * 0.44
      addSoftRadial(ctx, cx, cy, Math.min(w, h) * 0.52, 'rgba(99, 230, 234, 0.14)')
      const radii = [0.12, 0.21, 0.32, 0.46, 0.64, 0.85]
      const baseR = Math.min(w, h)
      radii.forEach((rf, idx) => {
        const r = baseR * rf
        ctx.beginPath()
        ctx.arc(cx, cy, r, 0, Math.PI * 2)
        ctx.strokeStyle = idx === 2 ? 'rgba(99, 230, 234, 0.26)' : 'rgba(148, 163, 184, 0.11)'
        ctx.lineWidth = (idx === 2 ? 1.3 : 0.8) * dpr
        ctx.stroke()
        // Fine Swiss-instrument orbital node dot
        const ang = -0.6 + idx * 1.05
        const nx = cx + Math.cos(ang) * r
        const ny = cy + Math.sin(ang) * r
        ctx.fillStyle = idx % 2 === 0 ? 'rgba(99, 230, 234, 0.65)' : 'rgba(203, 213, 225, 0.45)'
        ctx.beginPath()
        ctx.arc(nx, ny, (idx === 2 ? 3.2 : 2.0) * dpr, 0, Math.PI * 2)
        ctx.fill()
      })
      // Subtle degree crosshair lines
      ctx.strokeStyle = 'rgba(148, 163, 184, 0.06)'
      ctx.lineWidth = 0.7 * dpr
      for (let d = 0; d < 12; d++) {
        const a = (d * Math.PI) / 6
        ctx.beginPath()
        ctx.moveTo(cx + Math.cos(a) * baseR * 0.12, cy + Math.sin(a) * baseR * 0.12)
        ctx.lineTo(cx + Math.cos(a) * baseR * 0.9, cy + Math.sin(a) * baseR * 0.9)
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.45)
      break
    }

    case 'proc-violet-dusk-silk': {
      fillBaseGradient(ctx, w, h, '#07060F', '#121024', '#05050B', 145)
      addSoftRadial(ctx, w * 0.70, h * 0.34, w * 0.55, 'rgba(167, 139, 250, 0.15)')
      addSoftRadial(ctx, w * 0.30, h * 0.72, w * 0.45, 'rgba(56, 189, 248, 0.09)')
      for (let i = 0; i < 14; i++) {
        const t = i / 13
        ctx.beginPath()
        for (let x = 0; x <= w; x += Math.max(6, Math.round(w / 140))) {
          const nx = x / w
          const y = h * (0.14 + t * 0.76) + Math.sin(nx * 3.2 - t * 2.1) * h * 0.09
          if (x === 0) ctx.moveTo(x, y)
          else ctx.lineTo(x, y)
        }
        ctx.strokeStyle = i % 3 === 0 ? 'rgba(196, 181, 253, 0.20)' : 'rgba(139, 92, 246, 0.075)'
        ctx.lineWidth = (i % 3 === 0 ? 1.3 : 0.75) * dpr
        ctx.stroke()
      }
      drawVignette(ctx, w, h, 0.46)
      break
    }

    case 'proc-prism-refraction': {
      fillBaseGradient(ctx, w, h, '#000000', '#05080E', '#000000', 140)
      ctx.save()
      ctx.translate(w * 0.64, h * 0.45)
      ctx.rotate(-0.46)
      const bands: Array<[number, number, string]> = [
        [-90, 80, 'rgba(14, 165, 233, 0.11)'],
        [-22, 48, 'rgba(99, 230, 234, 0.18)'],
        [14, 30, 'rgba(224, 242, 254, 0.16)'],
        [44, 52, 'rgba(16, 185, 129, 0.11)'],
      ]
      for (const [offset, width, col] of bands) {
        const g = ctx.createLinearGradient(0, (offset - width) * scale, 0, (offset + width) * scale)
        g.addColorStop(0, 'rgba(0,0,0,0)')
        g.addColorStop(0.5, col)
        g.addColorStop(1, 'rgba(0,0,0,0)')
        ctx.fillStyle = g
        ctx.fillRect(-w, (offset - width) * scale, w * 2, width * 2 * scale)
      }
      ctx.restore()
      drawVignette(ctx, w, h, 0.5)
      break
    }

    case 'proc-arctic-isobars': {
      fillBaseGradient(ctx, w, h, '#050C12', '#0B1A24', '#04090E', 150)
      const centers: Array<[number, number, number]> = [
        [w * 0.72, h * 0.34, 1.0],
        [w * 0.34, h * 0.68, 0.72],
      ]
      for (const [cx, cy, mult] of centers) {
        for (let k = 1; k <= 12; k++) {
          ctx.beginPath()
          const rBase = k * 34 * scale * mult * dpr
          for (let a = 0; a <= Math.PI * 2 + 0.08; a += 0.08) {
            const wobble = 1 + 0.12 * Math.sin(a * 3 + k * 0.4) + 0.06 * Math.cos(a * 5 - k * 0.3)
            const x = cx + Math.cos(a) * rBase * wobble * 1.25
            const y = cy + Math.sin(a) * rBase * wobble * 0.82
            if (a === 0) ctx.moveTo(x, y)
            else ctx.lineTo(x, y)
          }
          const major = k % 4 === 0
          ctx.strokeStyle = major ? 'rgba(125, 211, 252, 0.22)' : 'rgba(148, 163, 184, 0.08)'
          ctx.lineWidth = (major ? 1.2 : 0.7) * dpr
          ctx.stroke()
        }
      }
      drawVignette(ctx, w, h, 0.46)
      break
    }

    case 'proc-velvet-monochrome':
    default: {
      fillBaseGradient(ctx, w, h, '#07090D', '#10141C', '#050609', 140)
      addSoftRadial(ctx, w * 0.70, h * 0.32, w * 0.60, 'rgba(148, 163, 184, 0.09)')
      addSoftRadial(ctx, w * 0.25, h * 0.80, w * 0.48, 'rgba(99, 230, 234, 0.05)')
      drawVignette(ctx, w, h, 0.5)
      break
    }
  }

  ctx.restore()
}

const procThumbCache = new Map<string, string>()

export function getProceduralThumbDataURL(id: string): string {
  const cached = procThumbCache.get(id)
  if (cached) return cached
  if (typeof document === 'undefined') return ''
  const c = document.createElement('canvas')
  renderProceduralWallpaper(c, id, 240, 135, 1)
  const url = c.toDataURL('image/webp', 0.82)
  procThumbCache.set(id, url)
  return url
}
