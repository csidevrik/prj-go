import React, { useCallback, useEffect, useState } from 'react'
import { accion, diaNoticiero, leerAlarmaSonando, leerEstado, type AlarmaSonando, type Estado, type Programa } from './api'
import { VistaAlarmas } from './Alarmas'

type Vista = 'inicio' | 'capitulos' | 'alarmas' | 'musica' | `programa:${string}`

function saludo(h: number) {
  if (h < 12) return 'Buenos días'
  if (h < 19) return 'Buenas tardes'
  return 'Buenas noches'
}

function useReloj() {
  const [ahora, setAhora] = useState(() => new Date())
  useEffect(() => {
    const t = setInterval(() => setAhora(new Date()), 15_000)
    return () => clearInterval(t)
  }, [])
  return ahora
}

// Ventana abierta por la alarma (…/?alarma=id): al confirmar se cierra.
const abiertaPorAlarma = new URLSearchParams(location.search).has('alarma')

export function App() {
  const ahora = useReloj()
  const [estado, setEstado] = useState<Estado | null>(null)
  const [sinConexion, setSinConexion] = useState(false)
  const [confirmarApagado, setConfirmarApagado] = useState(false)
  const [vista, setVista] = useState<Vista>('inicio')
  const [sonando, setSonando] = useState<AlarmaSonando | null>(null)

  const refrescar = useCallback(() => {
    leerEstado()
      .then((e) => {
        setEstado(e)
        setSonando(e.alarma)
        setSinConexion(false)
      })
      .catch(() => setSinConexion(true))
  }, [])

  useEffect(() => {
    refrescar()
    const t = setInterval(refrescar, 20_000)
    // La alarma se revisa más seguido (es una consulta liviana).
    const ta = setInterval(() => leerAlarmaSonando().then(setSonando).catch(() => {}), 3_000)
    // Al volver de ver un video, actualizar enseguida.
    const alVolver = () => document.visibilityState === 'visible' && refrescar()
    document.addEventListener('visibilitychange', alVolver)
    window.addEventListener('pageshow', refrescar)
    return () => {
      clearInterval(t)
      clearInterval(ta)
      document.removeEventListener('visibilitychange', alVolver)
      window.removeEventListener('pageshow', refrescar)
    }
  }, [refrescar])

  const fecha = ahora.toLocaleDateString('es-EC', { weekday: 'long', day: 'numeric', month: 'long' })
  const hora = ahora.toLocaleTimeString('es-EC', { hour: '2-digit', minute: '2-digit' })

  if (sonando) {
    return <AvisoAlarma alarma={sonando} alConfirmar={() => { setSonando(null); refrescar() }} />
  }

  if (estado && vista === 'capitulos') {
    return <VistaCapitulos estado={estado} alVolver={() => { setVista('inicio'); refrescar() }} />
  }
  if (estado && vista === 'musica') {
    return <VistaMusica musica={estado.musica_panel} alVolver={() => setVista('inicio')} />
  }
  if (estado && vista.startsWith('programa:')) {
    const p = estado.programas?.find((x) => `programa:${x.id}` === vista)
    if (p) return <VistaPrograma programa={p} alVolver={() => setVista('inicio')} />
  }
  if (estado && vista === 'alarmas') {
    return <VistaAlarmas alarmas={estado.alarmas} alCambiar={refrescar} alVolver={() => setVista('inicio')} />
  }

  const proxima = estado?.alarmas.filter((a) => a.activa)[0]

  return (
    <main className="pagina">
      <header className="cabecera">
        <h1>
          {saludo(ahora.getHours())}
          {estado?.nombre ? `, ${estado.nombre}` : ''}
        </h1>
        <div className="reloj">
          <span className="hora">{hora}</span>
          <span className="fecha">{fecha}</span>
        </div>
      </header>

      {sinConexion && <div className="aviso">Un momento… estoy preparando todo.</div>}

      {estado && (
        <>
          <section className="mosaico">
            <TarjetaSerie serie={estado.serie} alElegir={() => setVista('capitulos')} />
            {(estado.programas ?? []).map((p) => (
              <TarjetaPrograma key={p.id} programa={p} alElegir={() => setVista(`programa:${p.id}`)} />
            ))}
            <button className="tarjeta tarjeta-boton" onClick={() => setVista('musica')}>
              <span className="icono" aria-hidden>🎵</span>
              <span className="titulo">{estado.musica_panel.titulo}</span>
              <span className="detalle">
                {estado.musica_panel.artistas.map((a) => a.nombre).join(' · ') || 'Escuchar'}
              </span>
            </button>
          </section>

          <section className="lista">
            <Parlante parlante={estado.parlante} alCambiar={refrescar} />
            <button className="fila fila-boton" onClick={() => setVista('alarmas')}>
              <span className="icono-fila" aria-hidden>⏰</span>
              <span className="etiqueta">
                Recordatorios
                {proxima && <span className="sub">{proxima.hora} · {proxima.mensaje}</span>}
              </span>
              <span className="valor">
                {(() => { const n = estado.alarmas.filter((a) => a.activa).length; return estado.alarmas.length === 0 ? 'Agregar' : n === 1 ? '1 activo' : `${n} activos` })()} ›
              </span>
            </button>
            <div className="fila">
              <span className="icono-fila" aria-hidden>🌙</span>
              <span className="etiqueta">Apagado automático</span>
              <span className="valor">
                {estado.apagado ? `${estado.apagado.dia}, a las ${estado.apagado.hora}` : 'No programado'}
              </span>
            </div>
          </section>

          <footer className="pie">
            <button className="boton peligro" onClick={() => setConfirmarApagado(true)}>
              ⏻ Apagar
            </button>
          </footer>
        </>
      )}

      {confirmarApagado && <ConfirmarApagado alCancelar={() => setConfirmarApagado(false)} />}
    </main>
  )
}

// Música: un botón grande por artista, la mezcla y la lista de su cuenta.
function VistaMusica({ musica, alVolver }: { musica: Estado['musica_panel']; alVolver: () => void }) {
  const conCanciones = musica.artistas.filter((a) => a.canciones > 0)
  return (
    <main className="pagina">
      <header className="barra">
        <button className="boton" onClick={alVolver}>← Volver</button>
        <h1>{musica.titulo}</h1>
      </header>
      <p className="ayuda">Toca lo que quieras escuchar. Las canciones suenan mezcladas, una tras otra.</p>
      <section className="mosaico">
        {musica.artistas.map((a) => (
          <a
            key={a.id}
            className={`tarjeta${a.canciones ? '' : ' apagada'}`}
            href={a.canciones ? `/musica/${a.id}/` : undefined}
          >
            <span className="icono" aria-hidden>🎤</span>
            <span className="titulo">{a.nombre}</span>
            <span className="detalle">{a.canciones ? `${a.canciones} canciones ▶` : 'Buscando canciones…'}</span>
          </a>
        ))}
        {conCanciones.length > 1 && (
          <a className="tarjeta" href="/musica/todos/">
            <span className="icono" aria-hidden>🎶</span>
            <span className="titulo">Mezcla de todos</span>
            <span className="detalle">{conCanciones.map((a) => a.nombre).join(' y ')} ▶</span>
          </a>
        )}
        {musica.lista_cuenta && (
          <a className="tarjeta" href="/musica/cuenta/">
            <span className="icono" aria-hidden>❤️</span>
            <span className="titulo">Mi lista</span>
            <span className="detalle">Mi lista de YouTube ▶</span>
          </a>
        )}
      </section>
    </main>
  )
}

function TarjetaSerie({ serie, alElegir }: { serie: Estado['serie']; alElegir: () => void }) {
  const detalle = {
    seguir: `Seguir viendo el Capítulo ${serie.capitulo}`,
    empezar: `Ver el Capítulo ${serie.capitulo}`,
    fin: 'Ya viste todos ✓',
    vacio: 'Aún no hay capítulos',
  }[serie.estado]
  const puedeVer = serie.estado === 'seguir' || serie.estado === 'empezar'
  return (
    <div className="tarjeta destacada compuesta">
      <a className={`tarjeta-principal${puedeVer ? '' : ' apagada'}`} href={puedeVer ? '/serie/' : undefined} title={serie.titulo}>
        <span className="icono" aria-hidden>🍳</span>
        <span className="titulo">{serie.nombre}</span>
        <span className="detalle">
          {detalle}
          {puedeVer && <span className="play"> ▶</span>}
        </span>
      </a>
      {serie.total > 0 && (
        <button className="tarjeta-extra" onClick={alElegir}>
          Elegir otro capítulo ({serie.total} disponibles) ›
        </button>
      )}
    </div>
  )
}

const rutaPrograma = (p: Programa) => `/programa/${encodeURIComponent(p.id)}/`

function TarjetaPrograma({ programa: p, alElegir }: { programa: Programa; alElegir: () => void }) {
  let detalle: string
  let extra: string
  let puedeVer = true
  if (p.tipo === 'noticiero') {
    const e = p.emisiones?.[0]
    puedeVer = !!e
    detalle = !e ? 'Buscando noticieros…' : `${diaNoticiero(e.fecha)} · ${e.nombre}${e.visto ? ' ✓' : ''}`
    extra = 'Ver otro noticiero ›'
  } else {
    const parte = p.partes?.[p.parte]
    puedeVer = !!p.partes?.length
    detalle = !parte
      ? 'Preparando…'
      : p.fin
        ? 'Ya viste todo ✓ · Ver de nuevo'
        : p.seguir
          ? `Seguir viendo · ${parte.titulo}`
          : `Empezar · ${parte.titulo}`
    extra = 'Elegir otra parte ›'
  }
  return (
    <div className="tarjeta destacada compuesta">
      <a className={`tarjeta-principal${puedeVer ? '' : ' apagada'}`} href={puedeVer ? rutaPrograma(p) : undefined}>
        <span className="icono" aria-hidden>{p.icono}</span>
        <span className="titulo">{p.nombre}</span>
        <span className="detalle">
          {detalle}
          {puedeVer && <span className="play"> ▶</span>}
        </span>
      </a>
      {puedeVer && (
        <button className="tarjeta-extra" onClick={alElegir}>
          {extra}
        </button>
      )}
    </div>
  )
}

function VistaPrograma({ programa: p, alVolver }: { programa: Programa; alVolver: () => void }) {
  const base = rutaPrograma(p)
  return (
    <main className="pagina">
      <header className="barra">
        <button className="boton" onClick={alVolver}>← Volver</button>
        <h1>{p.nombre}</h1>
      </header>
      {p.tipo === 'noticiero' ? (
        <>
          <p className="ayuda">Toca el noticiero que quieres ver. El primero es el más reciente.</p>
          <section className="lista">
            {(p.emisiones ?? []).map((e, i) => (
              <a key={e.id} className={`fila fila-boton${i === 0 ? ' resaltada' : ''}`} href={`${base}?v=${encodeURIComponent(e.id)}`}>
                <span className="icono-fila" aria-hidden>📰</span>
                <span className="etiqueta">
                  {diaNoticiero(e.fecha)}
                  <span className="sub">{e.nombre}</span>
                </span>
                <span className={`valor${e.visto ? ' ok' : ''}`}>
                  {e.empezada ? 'A medias ▶' : e.visto ? 'Visto ✓' : i === 0 ? 'El más nuevo ▶' : ''}
                </span>
              </a>
            ))}
          </section>
        </>
      ) : (
        <>
          <p className="ayuda">Toca la parte desde donde quieres ver. Después siguen las demás en orden.</p>
          <section className="lista">
            {(p.partes ?? []).map((x, i) => (
              <a key={i} className={`fila fila-boton${x.actual ? ' resaltada' : ''}`} href={x.actual ? base : `${base}?lista=${i}`}>
                <span className="numero">{i + 1}</span>
                <span className="etiqueta">
                  {x.titulo}
                  {x.total > 0 && <span className="sub">{x.total} videos</span>}
                </span>
                <span className={`valor${x.vista ? ' ok' : ''}`}>
                  {x.actual ? (p.seguir ? `Vas en el video ${p.video} ▶` : 'Empezar ▶') : x.vista ? 'Visto ✓' : ''}
                </span>
              </a>
            ))}
          </section>
        </>
      )}
    </main>
  )
}

function VistaCapitulos({ estado, alVolver }: { estado: Estado; alVolver: () => void }) {
  const [error, setError] = useState('')
  const ver = async (n: number) => {
    try {
      await accion(`/api/serie/capitulo/${n}`)
      location.href = '/serie/'
    } catch (e) {
      setError(String((e as Error).message))
    }
  }
  return (
    <main className="pagina">
      <header className="barra">
        <button className="boton" onClick={alVolver}>← Volver</button>
        <h1>{estado.serie.nombre}</h1>
      </header>
      <p className="ayuda">Toca el capítulo que quieres ver. Después siguen los demás en orden.</p>
      {error && <div className="aviso error">{error}</div>}
      <section className="lista">
        {(estado.serie.capitulos ?? []).map((c) => (
          <button key={c.capitulo} className={`fila fila-boton${c.actual ? ' resaltada' : ''}`} onClick={() => ver(c.capitulo)}>
            <span className="numero">{String(c.capitulo).padStart(2, '0')}</span>
            <span className="etiqueta">
              Capítulo {c.capitulo}
              <span className="sub">{c.titulo}</span>
            </span>
            <span className={`valor${c.visto ? ' ok' : ''}`}>
              {c.actual ? 'Vas aquí ▶' : c.visto ? 'Visto ✓' : ''}
            </span>
          </button>
        ))}
      </section>
    </main>
  )
}

function AvisoAlarma({ alarma, alConfirmar }: { alarma: AlarmaSonando; alConfirmar: () => void }) {
  const [enviando, setEnviando] = useState(false)
  // La luz pulsa los primeros segundos de cada aviso y luego queda fija.
  const [, setTic] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setTic((x) => x + 1), 1000)
    return () => clearInterval(t)
  }, [])
  const segundos = (Date.now() - Date.parse(alarma.ultimo_aviso || alarma.desde)) / 1000
  const luz = !alarma.luz ? '' : segundos < alarma.luz_segundos ? ' latido' : ' calma'
  const confirmar = async () => {
    setEnviando(true)
    try {
      await accion('/api/alarma/confirmar')
    } catch {
      /* se reintenta con el próximo toque */
    }
    setEnviando(false)
    alConfirmar()
    if (abiertaPorAlarma) window.close()
  }
  return (
    <main className={`alarma${luz}`} style={{ '--luz': alarma.color || '#9141ac' } as React.CSSProperties}>
      <div className="luz-alerta" aria-hidden />
      <div className="campana" aria-hidden>⏰</div>
      <p className="alarma-mensaje">{alarma.mensaje}</p>
      <button className="boton gigante ok" onClick={confirmar} disabled={enviando} autoFocus>
        ✓ Sí, ya lo hice
      </button>
    </main>
  )
}

function Parlante({ parlante, alCambiar }: { parlante: Estado['parlante']; alCambiar: () => void }) {
  const [conectando, setConectando] = useState(false)
  const [error, setError] = useState('')
  const conectar = async () => {
    setConectando(true)
    setError('')
    try {
      await accion('/api/parlante/conectar')
    } catch {
      setError('No respondió. ¿Está encendido?')
    }
    setConectando(false)
    alCambiar()
  }
  return (
    <div className="fila">
      <span className="icono-fila" aria-hidden>🔊</span>
      <span className="etiqueta">
        {parlante.nombre}
        {error && <span className="sub error">{error}</span>}
      </span>
      {parlante.conectado ? (
        <span className="valor ok">Conectado ✓</span>
      ) : (
        <button className="boton" onClick={conectar} disabled={conectando}>
          {conectando ? 'Conectando…' : 'Conectar'}
        </button>
      )}
    </div>
  )
}

function ConfirmarApagado({ alCancelar }: { alCancelar: () => void }) {
  const [apagando, setApagando] = useState(false)
  const apagar = async () => {
    setApagando(true)
    try {
      await accion('/api/apagar')
    } catch {
      setApagando(false)
    }
  }
  return (
    <div className="velo" onClick={alCancelar}>
      <div className="dialogo" role="dialog" aria-modal onClick={(e) => e.stopPropagation()}>
        {apagando ? (
          <h2>Apagando… ¡Hasta pronto!</h2>
        ) : (
          <>
            <h2>¿Apagar la computadora?</h2>
            <div className="botones">
              <button className="boton grande" onClick={alCancelar} autoFocus>
                No
              </button>
              <button className="boton grande peligro" onClick={apagar}>
                Sí, apagar
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  )
}

