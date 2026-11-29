// Turns an image or text into 1-bit dots, 384 wide.
import { WIDTH } from './protocol.js'

function blankCanvas(height) {
  const c = document.createElement('canvas')
  c.width = WIDTH
  c.height = Math.max(1, Math.round(height))
  const ctx = c.getContext('2d')
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, c.width, c.height)
  return { c, ctx }
}

// rotate: 0/90/180/270. scale: % of the printable width. align: left/center/right.
export function imageCanvas(img, { rotate = 0, scale = 100, align = 'center' } = {}) {
  const sideways = rotate % 180 !== 0
  const srcW = sideways ? img.height : img.width
  const srcH = sideways ? img.width : img.height
  const w = Math.max(1, Math.round((WIDTH * scale) / 100))
  const h = (srcH * w) / srcW
  const { c, ctx } = blankCanvas(h)
  const x = align === 'left' ? 0 : align === 'right' ? WIDTH - w : (WIDTH - w) / 2
  ctx.translate(x + w / 2, h / 2)
  ctx.rotate((rotate * Math.PI) / 180)
  // After rotating, the image's own width runs along the rotated axis.
  const [dw, dh] = sideways ? [h, w] : [w, h]
  ctx.drawImage(img, -dw / 2, -dh / 2, dw, dh)
  return c
}

export function textCanvas(text, { size = 32, bold = false, align = 'left' } = {}) {
  const font = `${bold ? 'bold ' : ''}${size}px system-ui, sans-serif`
  const measure = blankCanvas(1).ctx
  measure.font = font
  const lines = []
  for (const para of text.split('\n')) {
    let line = ''
    for (let word of para.split(' ')) {
      // Break tokens wider than the paper (long URLs) instead of clipping them.
      while (measure.measureText(word).width > WIDTH) {
        let n = 1
        while (n < word.length && measure.measureText(word.slice(0, n + 1)).width <= WIDTH) n++
        if (line) lines.push(line)
        lines.push(word.slice(0, n))
        line = ''
        word = word.slice(n)
      }
      const test = line ? `${line} ${word}` : word
      if (line && measure.measureText(test).width > WIDTH) {
        lines.push(line)
        line = word
      } else line = test
    }
    lines.push(line)
  }
  const lineHeight = Math.round(size * 1.25)
  const { c, ctx } = blankCanvas(lines.length * lineHeight + 8)
  ctx.font = font
  ctx.fillStyle = '#000'
  ctx.textBaseline = 'top'
  ctx.textAlign = align
  const x = align === 'center' ? WIDTH / 2 : align === 'right' ? WIDTH : 0
  lines.forEach((l, i) => ctx.fillText(l, x, 4 + i * lineHeight))
  return c
}

// brightness: -100..100. dither: Floyd-Steinberg, otherwise plain threshold at 128.
export function toBits(canvas, { dither = true, brightness = 0 } = {}) {
  const { width, height } = canvas
  const data = canvas.getContext('2d').getImageData(0, 0, width, height).data
  const gray = new Float32Array(width * height)
  for (let i = 0; i < gray.length; i++) {
    const p = i * 4
    // Transparent pixels count as white paper.
    const a = data[p + 3] / 255
    const g = 0.299 * data[p] + 0.587 * data[p + 1] + 0.114 * data[p + 2]
    // Clamped: out-of-range values would leak huge errors into the dithering.
    gray[i] = Math.max(0, Math.min(255, g * a + 255 * (1 - a) + brightness * 1.28))
  }
  const bits = new Uint8Array(width * height)
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const i = y * width + x
      const black = gray[i] < 128
      bits[i] = black ? 1 : 0
      if (!dither) continue
      const err = gray[i] - (black ? 0 : 255)
      if (x + 1 < width) gray[i + 1] += (err * 7) / 16
      if (y + 1 < height) {
        if (x > 0) gray[i + width - 1] += (err * 3) / 16
        gray[i + width] += (err * 5) / 16
        if (x + 1 < width) gray[i + width + 1] += err / 16
      }
    }
  }
  return { bits, width, height }
}

export function drawBits(target, { bits, width, height }) {
  target.width = width
  target.height = height
  const ctx = target.getContext('2d')
  const img = ctx.createImageData(width, height)
  for (let i = 0; i < bits.length; i++) {
    const v = bits[i] ? 0 : 255
    img.data.set([v, v, v, 255], i * 4)
  }
  ctx.putImageData(img, 0, 0)
}
