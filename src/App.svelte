<script>
  import { buildJob } from './lib/protocol.js'
  import { connect, isSupported } from './lib/printer.js'
  import { imageCanvas, textCanvas, toBits, drawBits } from './lib/image.js'

  let printer = $state(null)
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
  // Defaults from the app's MX06 table (MX10 is treated as MX06), "middle" level, scale 0..200.
  let densityImage = $state(180)
  let densityText = $state(130)
  let chunkSize = $state(50)
  let delayMs = $state(30)

  let preview
  let result = null

  const log = (msg) => (logLines = [...logLines.slice(-30), msg])

  $effect(() => {
    const source = mode === 'image' ? img && imageCanvas(img) : text && textCanvas(text, { size, bold, align })
    if (!source) return
    // Dithering makes text edges grainy, so text uses a plain threshold.
    result = toBits(source, { dither: mode === 'image' && dither, brightness })
    drawBits(preview, result)
  })

  async function onConnect() {
    try {
      printer = await connect({ log, onDisconnect: () => ((printer = null), log('Desconectada')) })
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
      const job =
        mode === 'image'
          ? buildJob(result.bits, result.height, { density: densityImage, energy: 10000 })
          : buildJob(result.bits, result.height, { density: densityText, energy: 15000 })
      log(`Enviando ${result.height} líneas (${job.length} bytes)`)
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
      <button onclick={onConnect} disabled={!isSupported()}>Conectar impresora</button>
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
    {#if mode === 'image'}
      <label>Oscuridad <input type="range" min="0" max="200" step="10" bind:value={densityImage} /> {densityImage}</label>
    {:else}
      <label>Oscuridad <input type="range" min="0" max="200" step="10" bind:value={densityText} /> {densityText}</label>
    {/if}
  </section>

  <canvas bind:this={preview} class="preview" width="384" height="1"></canvas>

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
