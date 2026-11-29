// Web Bluetooth connection to a "51 78" printer.
import { cmd, signResponse, hex, FLOW_PAUSE, FLOW_RESUME } from './protocol.js'

// Web Bluetooth only exposes services listed up front. The original app scans every service,
// so we list the UUIDs these printers are known to use; the log shows which one matched.
const SERVICES = [
  0xae30, 0xaf30, 0xff00, 0xfff0, 0x18f0,
  'e7810a71-73ae-499d-8c15-faa9aef0c3f2',
  '49535343-fe7d-4ae5-8fa9-9fafd205e455',
]

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

export const isSupported = () => 'bluetooth' in navigator

// Opens Chrome's chooser. With a name, only that printer is listed (exact, case-sensitive match).
// Chrome has no stable way to reconnect without the chooser after a reload, so this is one click.
export function pick(name) {
  return navigator.bluetooth.requestDevice({
    // Without a name list everything: names vary in case ("mx10" vs "MX10").
    ...(name ? { filters: [{ name }] } : { acceptAllDevices: true }),
    optionalServices: SERVICES,
  })
}

// Works for a fresh device and for reconnecting the same device object (no chooser).
export async function connect(device, { log, onDisconnect }) {
  let connected = true
  // Assigned, not added, so reconnecting the same device doesn't stack handlers.
  device.ongattserverdisconnected = () => {
    connected = false
    onDisconnect()
  }
  const server = await device.gatt.connect()

  // Same rule as the app: first char with write and no read, first char with notify.
  let writer, notifier
  const services = await server.getPrimaryServices().catch(() => [])
  if (!services.length) {
    device.gatt.disconnect()
    throw new Error('Servicio Bluetooth desconocido. Mira el UUID en chrome://bluetooth-internals y añádelo a SERVICES en printer.js')
  }
  for (const service of services) {
    for (const c of await service.getCharacteristics()) {
      const p = c.properties
      if (!writer && (p.write || p.writeWithoutResponse) && !p.read) writer = c
      if (!notifier && (p.notify || p.indicate)) notifier = c
    }
    if (writer && notifier) break
  }
  if (!writer || !notifier) throw new Error('No encuentro las características de escritura/notificación')
  log(`Conectado a ${device.name}. Escritura ${writer.uuid}, avisos ${notifier.uuid}`)

  let paused = false
  let queue = Promise.resolve()
  // A signature written mid-job would land inside a split packet and corrupt the image lines,
  // so while sending it waits and goes out after the job.
  let sending = false
  let pendingSign = null
  const rawWrite = (bytes) =>
    writer.properties.writeWithoutResponse ? writer.writeValueWithoutResponse(bytes) : writer.writeValue(bytes)
  const write = (bytes) => (queue = queue.then(() => rawWrite(bytes)))

  notifier.oncharacteristicvaluechanged = async (e) => {
    const bytes = new Uint8Array(e.target.value.buffer)
    const h = hex(bytes).toLowerCase()
    if (h === FLOW_PAUSE) paused = true
    else if (h === FLOW_RESUME) paused = false
    else if (bytes[2] === 0xd6) {
      // Anti-clone challenge: 10 bytes starting at offset 6.
      const sign = await signResponse([...bytes.slice(6, 16)])
      if (sending) pendingSign = sign
      else {
        write(sign)
        log('Firma enviada a la impresora')
      }
    } else log(`← ${h}`)
  }
  await notifier.startNotifications()
  await write(Uint8Array.from(cmd.status()))

  return {
    name: device.name,
    disconnect: () => device.gatt.disconnect(),
    // The app waits 30 ms after every write (FlowWrite.mIntervalBetweenTwoPackage); without it
    // the printer drops lines and only feeds paper.
    async send(job, { chunkSize = 50, delayMs = 30, onProgress } = {}) {
      sending = true
      try {
        for (let i = 0; i < job.length; i += chunkSize) {
          while (paused && connected) await sleep(20)
          if (!connected) throw new Error('La impresora se ha desconectado')
          await write(job.slice(i, i + chunkSize))
          await sleep(delayMs)
          onProgress?.(Math.min(1, (i + chunkSize) / job.length))
        }
      } finally {
        sending = false
        if (pendingSign && connected) {
          await write(pendingSign)
          log('Firma enviada a la impresora')
        }
        pendingSign = null
      }
    },
  }
}
