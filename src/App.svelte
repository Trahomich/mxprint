<script>
  import { buildJob } from './lib/protocol.js'
  import { pick, connect, isSupported } from './lib/printer.js'
  import { imageCanvas, textCanvas, toBits, drawBits } from './lib/image.js'

  let printer = $state(null)
  // Device picked in this tab: reconnecting it needs no chooser. The name survives reloads.
  let device = $state.raw(null)
  let savedName = $state(localStorage.getItem('printerName'))
  let busy = $state(false)
  let connecting = $state(false)
  let dragging = $state(false)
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
    const source = mode === 'image' ? img && imageCanvas(img, { rotate, scale, align: place }) : text && textCanvas(text, { size: Math.min(120, Math.max(12, size || 32)), bold, align })
    if (!source) {
      // Nothing to print: drop the old result so Imprimir can't send stale content.
      preview.height = 1
      result = null
      return
    }
    // Dithering makes text edges grainy, so text uses a plain threshold.
    // Draw from a local: reading `result` here would make the effect depend on what it writes.
    const bits = toBits(source, { dither: mode === 'image' && dither, brightness })
    drawBits(preview, bits)
    result = bits
  })

  async function onConnect(other = false) {
    connecting = true
    try {
      if (other || !device) device = await pick(other ? undefined : savedName)
      printer = await connect(device, { log, onDisconnect: () => ((printer = null), log('Desconectada')) })
      savedName = device.name
      localStorage.setItem('printerName', device.name)
    } catch (e) {
      log(`Error al conectar: ${e.message}`)
    } finally {
      connecting = false
    }
  }

  async function loadFile(file) {
    if (!file?.type.startsWith('image/')) return
    try {
      img = await createImageBitmap(file)
      mode = 'image'
    } catch {
      log(`No se puede leer la imagen ${file.name}`)
    }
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

<header>
  <div class="brand">
    <img src="/favicon.svg" alt="" width="32" height="32" />
    <div>
      <h1>mxprint</h1>
      <p>Imprime en tu mini impresora térmica, sin la app.</p>
    </div>
  </div>

  <div class="connection">
    {#if printer}
      <span class="status on"><i></i>{printer.name}</span>
      <button class="ghost" onclick={() => printer.disconnect()}>Desconectar</button>
    {:else if savedName}
      <button class="ghost" onclick={() => onConnect(true)} disabled={!isSupported() || connecting}>Otra</button>
      <button class="primary" onclick={() => onConnect()} disabled={!isSupported() || connecting}>
        {connecting ? 'Conectando…' : `${device ? 'Reconectar' : 'Conectar'} ${savedName}`}
      </button>
    {:else}
      <button class="primary" onclick={() => onConnect(true)} disabled={!isSupported() || connecting}>
        {connecting ? 'Conectando…' : 'Conectar impresora'}
      </button>
    {/if}
  </div>
</header>

{#if !isSupported()}
  <p class="warn">Este navegador no tiene Bluetooth web. Usa Chrome o Edge (en iPhone, el navegador Bluefy).</p>
{/if}

<main>
  <section class="card controls">
    <div class="tabs" role="radiogroup" aria-label="Qué imprimir">
      <label class:active={mode === 'image'}><input type="radio" bind:group={mode} value="image" /> Imagen</label>
      <label class:active={mode === 'text'}><input type="radio" bind:group={mode} value="text" /> Texto</label>
    </div>

    {#if mode === 'image'}
      <label
        class="drop"
        class:over={dragging}
        ondragover={(e) => (e.preventDefault(), (dragging = true))}
        ondragleave={() => (dragging = false)}
        ondrop={(e) => (e.preventDefault(), (dragging = false), loadFile(e.dataTransfer?.files[0]))}
      >
        <input type="file" accept="image/*" onchange={(e) => loadFile(e.currentTarget.files[0])} />
        <b>{img ? 'Cambiar imagen' : 'Elige una imagen'}</b>
        <span>o arrástrala aquí, o pégala con ⌘V</span>
      </label>

      <div class="field">
        <span>Tamaño <output>{scale}%</output></span>
        <input type="range" min="10" max="100" bind:value={scale} />
      </div>
      <div class="field inline">
        <div class="segmented" role="radiogroup" aria-label="Posición">
          {#each [['left', 'Izquierda'], ['center', 'Centro'], ['right', 'Derecha']] as [value, label]}
            <label class:active={place === value}><input type="radio" bind:group={place} {value} />{label}</label>
          {/each}
        </div>
        <button class="ghost" onclick={() => (rotate = (rotate + 90) % 360)}>↻ Rotar</button>
      </div>
      <label class="check"><input type="checkbox" bind:checked={dither} /> Tramado <small>(mejor para fotos)</small></label>
    {:else}
      <textarea rows="5" bind:value={text} placeholder="Escribe algo…"></textarea>
      <div class="field">
        <span>Tamaño de letra <output>{size}px</output></span>
        <input type="range" min="12" max="120" bind:value={size} />
      </div>
      <div class="field inline">
        <div class="segmented" role="radiogroup" aria-label="Alineación">
          {#each [['left', 'Izquierda'], ['center', 'Centro'], ['right', 'Derecha']] as [value, label]}
            <label class:active={align === value}><input type="radio" bind:group={align} {value} />{label}</label>
          {/each}
        </div>
        <label class="check"><input type="checkbox" bind:checked={bold} /> Negrita</label>
      </div>
    {/if}

    <hr />

    <div class="field">
      <span>Brillo <output>{brightness > 0 ? '+' : ''}{brightness}</output></span>
      <input type="range" min="-100" max="100" bind:value={brightness} />
    </div>
    <div class="field">
      <span>Oscuridad <output>{darkness}</output></span>
      <input type="range" min="0" max="200" step="10" bind:value={darkness} />
    </div>

    <details>
      <summary>Avanzado</summary>
      <div class="field">
        <span>Bytes por envío</span>
        <select bind:value={chunkSize}>
          <option value={20}>20 (lento, seguro)</option>
          <option value={50}>50 (como la app original)</option>
          <option value={100}>100</option>
          <option value={180}>180</option>
        </select>
      </div>
      <div class="field">
        <span>Pausa entre envíos <output>{delayMs} ms</output></span>
        <input type="range" min="0" max="200" step="5" bind:value={delayMs} />
      </div>
      {#if logLines.length}<pre class="log">{logLines.join('\n')}</pre>{/if}
    </details>
  </section>

  <section class="output">
    <div class="printer">
      <div class="slot"></div>
      <!-- 57 mm paper, 48 mm (384 dots) printable in the middle. -->
      <div class="paper" class:empty={!result}>
        <canvas bind:this={preview} class="preview" width="384" height="1"></canvas>
        {#if !result}<p>{mode === 'image' ? 'Elige una imagen para verla aquí' : 'Escribe algo para verlo aquí'}</p>{/if}
      </div>
    </div>

    <button class="primary print" onclick={onPrint} disabled={!printer || busy || !result}>
      {#if busy}
        Imprimiendo… {Math.round(progress * 100)}%
        <span class="bar" style:width="{progress * 100}%"></span>
      {:else}
        Imprimir{#if result}<small>{Math.max(1, Math.round(result.height / 8))} mm de papel</small>{/if}
      {/if}
    </button>
    {#if !printer && result}<p class="hint">Conecta la impresora para imprimir.</p>{/if}
    {#if logLines.length}<p class="hint">{logLines.at(-1)}</p>{/if}
  </section>
</main>
