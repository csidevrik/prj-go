import { useCallback, useEffect, useRef, useState } from 'react'
import type { Timbre } from './api'

const MAX = 30 // segundos máximos del fragmento (igual que en timbres.go)
const MIN = 2
const DEFECTO = 15
const BARRAS = 900 // resolución de la forma de onda

// "milo-j-nino-official-video-128-ytshorts.savetube.me.mp3" → "Milo J Nino"
export function limpiarNombre(archivo: string) {
  let n = archivo.replace(/\.(mp3|m4a|ogg|oga|opus|wav|flac|aac|webm)$/i, '')
  n = n.replace(/\.(me|com|net|org|io|cc|to)$/i, '').replace(/[-_.]+/g, ' ')
  const basura = /\b(official|oficial|video|videoclip|audio|lyrics?|letra|visualizer|music|hd|hq|4k|\d{2,3}\s?kbps|128|192|256|320|ytshorts|savetube|spotdown|ssstik|y2mate|mp3|ft)\b/gi
  n = n.replace(/\(.*?\)|\[.*?\]/g, ' ').replace(basura, ' ').replace(/\s+/g, ' ').trim()
  return n.replace(/(^|\s)\p{L}/gu, (c) => c.toUpperCase()) || 'Mi canción'
}

const mmss = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`
const decimas = (s: number) => `${mmss(s)}.${Math.floor((s % 1) * 10)}`

// Picos (máximo absoluto) por barra, para dibujar la forma de onda.
async function calcularPicos(f: File): Promise<{ picos: Float32Array; duracion: number }> {
  const ctx = new AudioContext()
  try {
    const audio = await ctx.decodeAudioData(await f.arrayBuffer())
    const canales = Array.from({ length: audio.numberOfChannels }, (_, c) => audio.getChannelData(c))
    const porBarra = Math.max(1, Math.floor(audio.length / BARRAS))
    const picos = new Float32Array(BARRAS)
    for (let b = 0; b < BARRAS; b++) {
      let max = 0
      const ini = b * porBarra
      for (let i = ini; i < ini + porBarra && i < audio.length; i += 4) {
        for (const d of canales) max = Math.max(max, Math.abs(d[i]))
      }
      picos[b] = max
    }
    return { picos, duracion: audio.duration }
  } finally {
    ctx.close()
  }
}

type Arrastre = null | 'inicio' | 'final' | { ancla: number; movido: boolean }

export function SubirCancion({ alListo, alCerrar }: { alListo: (t: Timbre) => void; alCerrar: () => void }) {
  const [archivo, setArchivo] = useState<File | null>(null)
  const [nombre, setNombre] = useState('')
  const [url, setUrl] = useState('')
  const [picos, setPicos] = useState<Float32Array | null>(null)
  const [duracion, setDuracion] = useState(0)
  const [inicio, setInicio] = useState(0)
  const [final, setFinal] = useState(DEFECTO)
  const [posicion, setPosicion] = useState(0)
  const [sonando, setSonando] = useState<'no' | 'todo' | 'seleccion'>('no')
  const [cargando, setCargando] = useState(false)
  const [subiendo, setSubiendo] = useState(false)
  const [error, setError] = useState('')
  const audio = useRef<HTMLAudioElement>(null)
  const lienzo = useRef<HTMLCanvasElement>(null)
  const arrastre = useRef<Arrastre>(null)

  useEffect(() => () => { if (url) URL.revokeObjectURL(url) }, [url])

  const elegir = async (f: File | undefined) => {
    if (!f) return
    setError('')
    audio.current?.pause()
    setArchivo(f)
    setNombre(limpiarNombre(f.name))
    setUrl(URL.createObjectURL(f))
    setPicos(null)
    setCargando(true)
    try {
      const r = await calcularPicos(f)
      setPicos(r.picos)
      setDuracion(r.duracion)
      setInicio(0)
      setFinal(Math.min(DEFECTO, r.duracion))
      setPosicion(0)
    } catch {
      setError('No pude leer ese archivo. ¿Es una canción (mp3, m4a, wav…)?')
      setArchivo(null)
    }
    setCargando(false)
  }

  // ── Dibujo ──
  const dibujar = useCallback(() => {
    const c = lienzo.current
    if (!c || !picos || !duracion) return
    const dpr = window.devicePixelRatio || 1
    const w = c.clientWidth
    const h = c.clientHeight
    if (c.width !== w * dpr) { c.width = w * dpr; c.height = h * dpr }
    const g = c.getContext('2d')!
    g.setTransform(dpr, 0, 0, dpr, 0, 0)
    const css = getComputedStyle(c)
    const color = (v: string) => css.getPropertyValue(v).trim()
    const x = (s: number) => (s / duracion) * w
    g.clearRect(0, 0, w, h)

    // Zona elegida
    g.fillStyle = color('--seleccion')
    g.fillRect(x(inicio), 0, x(final) - x(inicio), h)

    // Forma de onda (dentro de la zona, color fuerte)
    const medio = h / 2
    const ancho = w / picos.length
    for (let b = 0; b < picos.length; b++) {
      const t = (b / picos.length) * duracion
      g.fillStyle = t >= inicio && t <= final ? color('--onda-activa') : color('--onda')
      const alto = Math.max(1, picos[b] * (h * 0.46))
      g.fillRect(b * ancho, medio - alto, Math.max(1, ancho - 0.5), alto * 2)
    }

    // Marcadores de inicio y final (con "manija")
    for (const [s, etiqueta] of [[inicio, 'Inicio'], [final, 'Final']] as const) {
      g.fillStyle = color('--marcador')
      g.fillRect(x(s) - 1.5, 0, 3, h)
      g.beginPath()
      g.roundRect(x(s) - 9, 0, 18, 22, 5)
      g.fill()
      g.fillStyle = '#fff'
      g.font = 'bold 13px sans-serif'
      g.textAlign = 'center'
      g.fillText(etiqueta === 'Inicio' ? '[' : ']', x(s), 16)
    }

    // Posición de reproducción
    g.fillStyle = color('--cabezal')
    g.fillRect(x(posicion) - 1, 0, 2, h)
  }, [picos, duracion, inicio, final, posicion])

  useEffect(() => { dibujar() }, [dibujar])
  useEffect(() => {
    const r = () => dibujar()
    window.addEventListener('resize', r)
    return () => window.removeEventListener('resize', r)
  }, [dibujar])

  // Seguir la reproducción; si suena la selección, parar en el final.
  useEffect(() => {
    if (sonando === 'no') return
    let id = 0
    const paso = () => {
      const a = audio.current
      if (!a) return
      setPosicion(a.currentTime)
      if (sonando === 'seleccion' && a.currentTime >= final) {
        a.pause()
        setSonando('no')
        return
      }
      if (a.paused) { setSonando('no'); return }
      id = requestAnimationFrame(paso)
    }
    id = requestAnimationFrame(paso)
    return () => cancelAnimationFrame(id)
  }, [sonando, final])

  // ── Mover marcadores ──
  const ajustar = (ini: number, fin: number, mueve: 'inicio' | 'final') => {
    ini = Math.max(0, Math.min(ini, duracion))
    fin = Math.max(0, Math.min(fin, duracion))
    if (mueve === 'inicio') {
      ini = Math.min(ini, fin - MIN)
      ini = Math.max(ini, fin - MAX, 0)
    } else {
      fin = Math.max(fin, ini + MIN)
      fin = Math.min(fin, ini + MAX, duracion)
    }
    setInicio(ini)
    setFinal(fin)
  }

  const segundoEn = (e: React.PointerEvent) => {
    const r = lienzo.current!.getBoundingClientRect()
    return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * duracion
  }

  const alPresionar = (e: React.PointerEvent) => {
    if (!duracion) return
    lienzo.current!.setPointerCapture(e.pointerId)
    const s = segundoEn(e)
    const tolerancia = (12 / lienzo.current!.clientWidth) * duracion
    if (Math.abs(s - inicio) < tolerancia) arrastre.current = 'inicio'
    else if (Math.abs(s - final) < tolerancia) arrastre.current = 'final'
    else arrastre.current = { ancla: s, movido: false }
  }

  const alMover = (e: React.PointerEvent) => {
    const a = arrastre.current
    if (!a) {
      // Cursor de "mover" sobre los marcadores
      if (lienzo.current && duracion) {
        const s = segundoEn(e)
        const tol = (12 / lienzo.current.clientWidth) * duracion
        lienzo.current.style.cursor = Math.abs(s - inicio) < tol || Math.abs(s - final) < tol ? 'ew-resize' : 'crosshair'
      }
      return
    }
    const s = segundoEn(e)
    if (a === 'inicio') ajustar(s, final, 'inicio')
    else if (a === 'final') ajustar(inicio, s, 'final')
    else {
      // Arrastrar en un lugar vacío: nueva selección (como en Audacity)
      if (Math.abs(s - a.ancla) > (4 / lienzo.current!.clientWidth) * duracion) a.movido = true
      if (a.movido) {
        if (s >= a.ancla) ajustar(a.ancla, s, 'final')
        else ajustar(s, a.ancla, 'inicio')
      }
    }
  }

  const alSoltar = (e: React.PointerEvent) => {
    const a = arrastre.current
    arrastre.current = null
    // Un clic sin arrastrar: mover la reproducción ahí
    if (a && typeof a === 'object' && !a.movido && audio.current) {
      const s = segundoEn(e)
      audio.current.currentTime = s
      setPosicion(s)
    }
  }

  // ── Botones ──
  const reproducir = (que: 'todo' | 'seleccion') => {
    const a = audio.current
    if (!a) return
    if (sonando !== 'no') {
      a.pause()
      setSonando('no')
      return
    }
    if (que === 'seleccion' || a.currentTime >= duracion) a.currentTime = que === 'seleccion' ? inicio : 0
    a.play()
    setSonando(que)
  }

  const mover = (cual: 'inicio' | 'final', delta: number) =>
    cual === 'inicio' ? ajustar(inicio + delta, final, 'inicio') : ajustar(inicio, final + delta, 'final')

  const marcarAqui = (cual: 'inicio' | 'final') => {
    const s = audio.current?.currentTime ?? posicion
    if (cual === 'inicio') {
      // Mantener el largo actual al mover el inicio
      const largo = final - inicio
      ajustar(s, Math.min(s + largo, duracion), 'final')
      setInicio(Math.min(s, Math.max(0, duracion - MIN)))
    } else ajustar(inicio, s, 'final')
  }

  const subir = async () => {
    if (!archivo) return
    audio.current?.pause()
    setSubiendo(true)
    setError('')
    try {
      const q = new URLSearchParams({ nombre, desde: inicio.toFixed(2), hasta: final.toFixed(2) })
      const r = await fetch(`/api/timbres?${q}`, { method: 'POST', body: archivo })
      if (!r.ok) throw new Error((await r.text()).trim())
      alListo(await r.json())
    } catch (e) {
      setError((e as Error).message)
      setSubiendo(false)
    }
  }

  const largo = final - inicio

  return (
    <div className="velo">
      <div className="dialogo editor-cancion" role="dialog" aria-modal>
        <h2>🎵 Usar una canción</h2>

        {!archivo && (
          <>
            <p className="ayuda">Elige una canción (mp3, m4a, wav…). Después marcas qué parte quieres que suene.</p>
            <label className="boton grande sugerido archivo">
              📂 Elegir canción
              <input type="file" accept="audio/*,.mp3,.m4a,.ogg,.oga,.opus,.wav,.flac" hidden onChange={(e) => elegir(e.target.files?.[0])} />
            </label>
          </>
        )}

        {archivo && (
          <>
            <ol className="pasos">
              <li className={picos ? 'hecho' : ''}>Elegir la canción ✓</li>
              <li>Marcar la parte que te guste</li>
              <li>Escucharla y guardar</li>
            </ol>

            <label className="campo-simple">
              <span>Nombre del sonido</span>
              <input className="entrada" value={nombre} maxLength={60} onChange={(e) => setNombre(e.target.value)} />
            </label>

            <audio ref={audio} src={url} preload="auto" hidden onEnded={() => setSonando('no')} />

            {cargando && <div className="aviso">Leyendo la canción…</div>}

            {picos && (
              <>
                <div className="regla">
                  {Array.from({ length: Math.floor(duracion / 30) + 1 }, (_, i) => (
                    <span key={i} style={{ left: `${((i * 30) / duracion) * 100}%` }}>{mmss(i * 30)}</span>
                  ))}
                </div>
                <canvas
                  ref={lienzo}
                  className="onda"
                  onPointerDown={alPresionar}
                  onPointerMove={alMover}
                  onPointerUp={alSoltar}
                  aria-label="Forma de onda: arrastra los marcadores [ y ] para elegir la parte"
                />
                <p className="ayuda">
                  Arrastra los marcadores <strong>[</strong> y <strong>]</strong>, o arrastra sobre la onda para elegir otra parte
                  (como en Audacity). Un clic mueve la reproducción. Máximo {MAX} segundos.
                </p>

                <div className="reproduccion">
                  <button className="boton grande" onClick={() => reproducir('todo')}>
                    {sonando === 'todo' ? '⏸ Pausar' : '▶ Escuchar canción'}
                  </button>
                  <span className="tiempo">{decimas(posicion)} / {mmss(duracion)}</span>
                </div>

                <div className="marcas">
                  <div className="marca">
                    <span className="marca-titulo">[ Inicio</span>
                    <span className="marca-valor">{decimas(inicio)}</span>
                    <div className="acciones">
                      <button className="boton" onClick={() => mover('inicio', -1)} aria-label="Inicio 1 segundo antes">−1 s</button>
                      <button className="boton" onClick={() => marcarAqui('inicio')}>📍 Aquí</button>
                      <button className="boton" onClick={() => mover('inicio', 1)} aria-label="Inicio 1 segundo después">+1 s</button>
                    </div>
                  </div>
                  <div className="marca">
                    <span className="marca-titulo">Final ]</span>
                    <span className="marca-valor">{decimas(final)}</span>
                    <div className="acciones">
                      <button className="boton" onClick={() => mover('final', -1)} aria-label="Final 1 segundo antes">−1 s</button>
                      <button className="boton" onClick={() => marcarAqui('final')}>📍 Aquí</button>
                      <button className="boton" onClick={() => mover('final', 1)} aria-label="Final 1 segundo después">+1 s</button>
                    </div>
                  </div>
                  <div className="marca resumen">
                    <span className="marca-titulo">Duración</span>
                    <span className="marca-valor">{largo.toFixed(1)} s</span>
                    <button className="boton sugerido" onClick={() => reproducir('seleccion')}>
                      {sonando === 'seleccion' ? '⏸ Parar' : '▶ Escuchar la parte'}
                    </button>
                  </div>
                </div>
              </>
            )}
          </>
        )}

        {error && <div className="aviso error">{error}</div>}
        <div className="botones">
          {archivo && (
            <label className="boton grande archivo-otro">
              Otra canción
              <input type="file" accept="audio/*,.mp3,.m4a,.ogg,.oga,.opus,.wav,.flac" hidden onChange={(e) => elegir(e.target.files?.[0])} />
            </label>
          )}
          <button className="boton grande" onClick={alCerrar}>Cancelar</button>
          <button className="boton grande sugerido" onClick={subir} disabled={!picos || subiendo}>
            {subiendo ? 'Guardando…' : '✓ Guardar sonido'}
          </button>
        </div>
      </div>
    </div>
  )
}
