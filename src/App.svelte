<script>
  import { buildJob } from './lib/protocol.js'
  import { pick, connect, isSupported } from './lib/printer.js'
  import { imageCanvas, textCanvas, toBits, drawBits } from './lib/image.js'

  let printer = $state(null)
  // Device picked in this tab: reconnecting it needs no chooser. The name survives reloads.
  let device = $state.raw(null)
  let savedName = $state(localStorage.getItem('printerName'))
  let busy = $state(false)
  let progress = $state(0)
  let logLines = $state([])

  let mode = $state('image')
  let img = $state.raw(null)
  let text = $state('Hola!')
  let size = $state(32)
  let bold = $state(false)
  let align = $state('left')
  let dither = $state(true)
  let brightness = $state(0)
  // 0..200. Drives both density (F2) and energy (AF): the app changes both per level, and the
  // MX10 showed no change with F2 alone. 130 is close to the app's text "middle" (F2 130, AF 15000).
  let darkness = $state(130)
  let rotate = $state(0)
  let scale = $state(100)
  let place = $state('center')
  let chunkSize = $state(50)
  let delayMs = $state(30)

  let preview
  let result = $state.raw(null)

  const log = (msg) => (logLines = [...logLines.slice(-30), msg])

  $effect(() => {
    const source = mode === 'image' ? img && imageCanvas(img, { rotate, scale, align: place }) : text && textCanvas(text, { size, bold, align })
    if (!source) return
    // Dithering makes text edges grainy, so text uses a plain threshold.
    // Draw from a local: reading `result` here would make the effect depend on what it writes.
    const bits = toBits(source, { dither: mode === 'image' && dither, brightness })
    drawBits(preview, bits)
    result = bits
  })

  async function onConnect(other = false) {
    try {
      if (other || !device) device = await pick(other ? undefined : savedName)
      printer = await connect(device, { log, onDisconnect: () => ((printer = null), log('Desconectada')) })
      savedName = device.name
      localStorage.setItem('printerName', device.name)
    } catch (e) {
      log(`Error al conectar: ${e.message}`)
    }
  }

  async function loadFile(file) {
    if (!file?.type.startsWith('image/')) return
    img = await createImageBitmap(file)
    mode = 'image'
  }

  async function onPrint() {
    if (!result) return
    busy = true
    progress = 0
    try {
      // 0 -> 6000, 130 -> 15100, 200 -> 20000 (the app's max).
      const energy = 6000 + darkness * 70
      const job = buildJob(result.bits, result.height, { density: darkness, energy })
      log(`Enviando ${result.height} líneas (${job.length} bytes), densidad ${darkness}, energía ${energy}`)
      await printer.send(job, { chunkSize, delayMs, onProgress: (p) => (progress = p) })
      log('Enviado')
    } catch (e) {
      log(`Error al imprimir: ${e.message}`)
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onpaste={(e) => loadFile(e.clipboardData?.files[0])} />

<main>
  <h1>Mini impresora</h1>

  {#if !isSupported()}
    <p class="warn">Este navegador no tiene Bluetooth web. Usa Chrome o Edge (en iPhone, Bluefy).</p>
  {/if}

  <section class="row">
    {#if printer}
      <span>Conectada: <b>{printer.name}</b></span>
      <button onclick={() => printer.disconnect()}>Desconectar</button>
    {:else}
      {#if savedName}
        <button onclick={() => onConnect()} disabled={!isSupported()}>{device ? 'Reconectar' : 'Conectar'} a {savedName}</button>
        <button onclick={() => onConnect(true)} disabled={!isSupported()}>Otra impresora</button>
      {:else}
        <button onclick={() => onConnect(true)} disabled={!isSupported()}>Conectar impresora</button>
      {/if}
    {/if}
  </section>

  <section class="row">
    <label><input type="radio" bind:group={mode} value="image" /> Imagen</label>
    <label><input type="radio" bind:group={mode} value="text" /> Texto</label>
  </section>

  {#if mode === 'image'}
    <section>
      <input type="file" accept="image/*" onchange={(e) => loadFile(e.currentTarget.files[0])} />
      <small>También puedes pegar una imagen con Cmd+V.</small>
      <div class="row">
        <button onclick={() => (rotate = (rotate + 90) % 360)}>Rotar 90°</button>
        <label>Tamaño <input type="range" min="10" max="100" bind:value={scale} /> {scale}%</label>
        <select bind:value={place}>
          <option value="left">Izquierda</option>
          <option value="center">Centro</option>
          <option value="right">Derecha</option>
        </select>
      </div>
    </section>
  {:else}
    <section>
      <textarea rows="4" bind:value={text}></textarea>
      <div class="row">
        <label>Tamaño <input type="number" min="12" max="120" bind:value={size} /></label>
        <label><input type="checkbox" bind:checked={bold} /> Negrita</label>
        <select bind:value={align}>
          <option value="left">Izquierda</option>
          <option value="center">Centro</option>
          <option value="right">Derecha</option>
        </select>
      </div>
    </section>
  {/if}

  <section class="row">
    {#if mode === 'image'}<label><input type="checkbox" bind:checked={dither} /> Tramado (fotos)</label>{/if}
    <label>Brillo <input type="range" min="-100" max="100" bind:value={brightness} /></label>
    <label>Oscuridad <input type="range" min="0" max="200" step="10" bind:value={darkness} /> {darkness}</label>
  </section>

  <!-- 57 mm paper, 48 mm (384 dots) printable in the middle. -->
  <div class="paper">
    <canvas bind:this={preview} class="preview" width="384" height="1"></canvas>
  </div>
  {#if result}<small>{(result.height / 8).toFixed(0)} mm de papel</small>{/if}

  <section class="row">
    <button onclick={onPrint} disabled={!printer || busy}>Imprimir</button>
    {#if busy}<progress value={progress}></progress>{/if}
  </section>

  <details>
    <summary>Avanzado</summary>
    <label>Bytes por envío
      <select bind:value={chunkSize}>
        <option value={20}>20 (lento, seguro)</option>
        <option value={50}>50 (como la app original)</option>
        <option value={100}>100</option>
        <option value={180}>180</option>
      </select>
    </label>
    <label>Pausa entre envíos (ms) <input type="number" min="0" max="200" bind:value={delayMs} /></label>
  </details>

  <pre class="log">{logLines.join('\n')}</pre>
</main>
