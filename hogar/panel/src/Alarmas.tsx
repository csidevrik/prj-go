import { useEffect, useRef, useState } from 'react'
import { accion, leerTimbres, NOMBRES_DIAS, textoDias, type Alarma, type Timbre } from './api'
import { MiVoz } from './MiVoz'
import { SubirCancion } from './SubirCancion'

const NUEVA: Alarma = { id: '', hora: '22:00', mensaje: '', dias: [], activa: true, insistir: true, sin_luz: false, grabacion: false, timbre: '' }

export function VistaAlarmas({
  alarmas,
  alCambiar,
  alVolver,
}: {
  alarmas: Alarma[]
  alCambiar: () => void
  alVolver: () => void
}) {
  const [editando, setEditando] = useState<Alarma | null>(null)
  const [borrando, setBorrando] = useState<Alarma | null>(null)
  const [grabando, setGrabando] = useState<Alarma | null>(null)
  const [aviso, setAviso] = useState('')

  const hacer = async (fn: () => Promise<void>, ok?: string) => {
    setAviso('')
    try {
      await fn()
      if (ok) setAviso(ok)
    } catch (e) {
      setAviso('⚠️ ' + (e as Error).message)
    }
    alCambiar()
  }

  if (editando) {
    return (
      <EditorAlarma
        inicial={editando}
        alCancelar={() => setEditando(null)}
        alGuardar={async (a) => {
          await accion('/api/alarmas', a)
          setEditando(null)
          alCambiar()
        }}
      />
    )
  }

  return (
    <main className="pagina">
      <header className="barra">
        <button className="boton" onClick={alVolver}>← Volver</button>
        <h1>Recordatorios</h1>
      </header>
      <p className="ayuda">
        A la hora indicada suena una campana y la computadora lee el mensaje en voz alta.
      </p>
      {aviso && <div className="aviso">{aviso}</div>}

      {alarmas.length > 0 && (
        <section className="lista">
          {alarmas.map((a) => (
            <div key={a.id} className={`fila alarma-fila${a.activa ? '' : ' inactiva'}`}>
              <span className="hora-alarma">{a.hora}</span>
              <span className="etiqueta">
                {a.mensaje}
                <span className="sub">
                  {textoDias(a.dias)} · {a.grabacion ? '🎙 Con tu voz' : '🤖 Voz de la computadora'}
                </span>
              </span>
              <span className="acciones">
                <Interruptor
                  activo={a.activa}
                  etiqueta={a.activa ? 'Activa' : 'Apagada'}
                  alCambiar={(v) => hacer(() => accion('/api/alarmas', { ...a, activa: v }))}
                />
                <button className="boton" onClick={() => hacer(() => accion(`/api/alarmas/${a.id}/probar`), '🔊 Sonando ahora…')}>
                  Probar
                </button>
                <button className="boton" onClick={() => setGrabando(a)}>🎙 Mi voz</button>
                <button className="boton" onClick={() => setEditando(a)}>Cambiar</button>
                <button className="boton" onClick={() => setBorrando(a)} aria-label="Borrar">🗑</button>
              </span>
            </div>
          ))}
        </section>
      )}

      <div>
        <button className="boton grande sugerido" onClick={() => setEditando({ ...NUEVA })}>
          + Nuevo recordatorio
        </button>
      </div>

      {grabando && (
        <MiVoz
          alarma={grabando}
          alCerrar={() => {
            setGrabando(null)
            alCambiar()
          }}
        />
      )}

      {borrando && (
        <div className="velo" onClick={() => setBorrando(null)}>
          <div className="dialogo" role="dialog" aria-modal onClick={(e) => e.stopPropagation()}>
            <h2>¿Borrar el recordatorio de las {borrando.hora}?</h2>
            <p className="ayuda">{borrando.mensaje}</p>
            <div className="botones">
              <button className="boton grande" onClick={() => setBorrando(null)} autoFocus>No</button>
              <button
                className="boton grande peligro"
                onClick={() => {
                  const id = borrando.id
                  setBorrando(null)
                  hacer(() => accion(`/api/alarmas/${id}/borrar`))
                }}
              >
                Sí, borrar
              </button>
            </div>
          </div>
        </div>
      )}
    </main>
  )
}

function EditorAlarma({
  inicial,
  alGuardar,
  alCancelar,
}: {
  inicial: Alarma
  alGuardar: (a: Alarma) => Promise<void>
  alCancelar: () => void
}) {
  const [a, setA] = useState<Alarma>({ ...inicial, dias: inicial.dias?.length ? inicial.dias : [0, 1, 2, 3, 4, 5, 6] })
  const [error, setError] = useState('')
  const [guardando, setGuardando] = useState(false)
  const dias = a.dias ?? []

  const alternarDia = (d: number) =>
    setA({ ...a, dias: dias.includes(d) ? dias.filter((x) => x !== d) : [...dias, d].sort() })

  const guardar = async () => {
    if (!a.mensaje.trim()) return setError('Escribe el mensaje que se va a leer.')
    if (dias.length === 0) return setError('Elige al menos un día.')
    setGuardando(true)
    try {
      await alGuardar(a)
    } catch (e) {
      setError((e as Error).message)
      setGuardando(false)
    }
  }

  return (
    <main className="pagina">
      <header className="barra">
        <button className="boton" onClick={alCancelar}>← Cancelar</button>
        <h1>{inicial.id ? 'Cambiar recordatorio' : 'Nuevo recordatorio'}</h1>
      </header>

      <section className="lista formulario">
        <label className="fila campo">
          <span className="etiqueta">Hora</span>
          <input
            type="time"
            className="entrada hora-entrada"
            value={a.hora}
            onChange={(e) => setA({ ...a, hora: e.target.value })}
          />
        </label>
        <label className="fila campo vertical">
          <span className="etiqueta">Mensaje que se leerá en voz alta</span>
          <textarea
            className="entrada"
            rows={3}
            maxLength={500}
            placeholder="Ej.: ¡Hora de tomar la pastilla! Está en el mueble."
            value={a.mensaje}
            onChange={(e) => setA({ ...a, mensaje: e.target.value })}
          />
        </label>
        <div className="fila campo vertical">
          <span className="etiqueta">Días</span>
          <div className="dias">
            {[1, 2, 3, 4, 5, 6, 0].map((d) => (
              <button
                key={d}
                type="button"
                className={`chip${dias.includes(d) ? ' marcado' : ''}`}
                aria-pressed={dias.includes(d)}
                onClick={() => alternarDia(d)}
              >
                {NOMBRES_DIAS[d]}
              </button>
            ))}
          </div>
        </div>
        <ElegirTimbre valor={a.timbre} alCambiar={(timbre) => setA({ ...a, timbre })} />
        <div className="fila campo">
          <span className="etiqueta">
            Repetir hasta que confirme
            <span className="sub">Vuelve a avisar cada 5 minutos si nadie toca “Ya lo hice”</span>
          </span>
          <Interruptor activo={a.insistir} etiqueta="" alCambiar={(v) => setA({ ...a, insistir: v })} />
        </div>
        <div className="fila campo">
          <span className="etiqueta">
            Luz de alerta
            <span className="sub">La pantalla se ilumina de color púrpura con un pulso lento</span>
          </span>
          <Interruptor activo={!a.sin_luz} etiqueta="" alCambiar={(v) => setA({ ...a, sin_luz: !v })} />
        </div>
      </section>

      {error && <div className="aviso error">{error}</div>}
      <div className="botones derecha">
        <button className="boton grande" onClick={alCancelar}>Cancelar</button>
        <button className="boton grande sugerido" onClick={guardar} disabled={guardando}>
          {guardando ? 'Guardando…' : 'Guardar'}
        </button>
      </div>
    </main>
  )
}

// Sonido antes del mensaje, con botón para escucharlo.
function ElegirTimbre({ valor, alCambiar }: { valor: string; alCambiar: (v: string) => void }) {
  const [timbres, setTimbres] = useState<Timbre[]>([])
  const [sonando, setSonando] = useState(false)
  const [subir, setSubir] = useState(false)
  const audio = useRef<HTMLAudioElement | null>(null)
  useEffect(() => {
    leerTimbres().then(setTimbres)
    return () => audio.current?.pause()
  }, [])
  const id = valor || 'despertador'
  const actual = timbres.find((t) => t.id === id)

  const borrar = async () => {
    try {
      await accion(`/api/timbres/${id}/borrar`)
      alCambiar('')
      setTimbres(await leerTimbres())
    } catch {
      /* nada */
    }
  }

  const escuchar = (cual: string) => {
    audio.current?.pause()
    if (cual === 'ninguno') return setSonando(false)
    const a = new Audio(`/api/timbres/${cual}`)
    audio.current = a
    a.onended = () => setSonando(false)
    // Igual que en la alarma: máximo 8 s (15 s las canciones subidas).
    const max = timbres.find((t) => t.id === cual)?.propio ? 15000 : 8000
    setTimeout(() => { if (audio.current === a) { a.pause(); setSonando(false) } }, max)
    a.play().then(() => setSonando(true)).catch(() => setSonando(false))
  }

  return (
    <div className="fila campo">
      <span className="etiqueta">
        Sonido antes del mensaje
        <span className="sub">Suena primero para llamar la atención</span>
      </span>
      <span className="acciones">
        <select
          className="entrada"
          value={id}
          onChange={(e) => {
            alCambiar(e.target.value)
            escuchar(e.target.value)
          }}
        >
          {timbres.map((t) => (
            <option key={t.id} value={t.id}>{t.nombre}</option>
          ))}
          <option value="ninguno">Ninguno (directo al mensaje)</option>
        </select>
        <button
          type="button"
          className="boton"
          disabled={id === 'ninguno'}
          onClick={() => (sonando ? (audio.current?.pause(), setSonando(false)) : escuchar(id))}
        >
          {sonando ? '■ Parar' : '▶ Escuchar'}
        </button>
        <button type="button" className="boton" onClick={() => setSubir(true)}>🎵 Subir canción</button>
        {actual?.propio && (
          <button type="button" className="boton" onClick={borrar} aria-label="Borrar este sonido">🗑</button>
        )}
      </span>
      {subir && (
        <SubirCancion
          alCerrar={() => setSubir(false)}
          alListo={async (t) => {
            setSubir(false)
            setTimbres(await leerTimbres())
            alCambiar(t.id)
            setTimeout(() => escuchar(t.id), 100)
          }}
        />
      )}
    </div>
  )
}

function Interruptor({ activo, etiqueta, alCambiar }: { activo: boolean; etiqueta: string; alCambiar: (v: boolean) => void }) {
  return (
    <button
      role="switch"
      aria-checked={activo}
      className={`interruptor${activo ? ' activo' : ''}`}
      onClick={() => alCambiar(!activo)}
      title={etiqueta}
    >
      <span className="perilla" />
    </button>
  )
}
