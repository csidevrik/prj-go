import { useEffect, useRef, useState } from 'react'
import { accion, type Alarma } from './api'
import { Grabadora } from './grabadora'

const MAX_SEGUNDOS = 30

type Paso = 'inicio' | 'grabando' | 'procesando' | 'lista'

// Diálogo para grabar tu voz y que la alarma la use en vez de la de la computadora.
export function MiVoz({ alarma, alCerrar }: { alarma: Alarma; alCerrar: () => void }) {
  const [paso, setPaso] = useState<Paso>('inicio')
  const [segundos, setSegundos] = useState(0)
  const [nueva, setNueva] = useState<Blob | null>(null)
  const [tiene, setTiene] = useState(alarma.grabacion)
  const [error, setError] = useState('')
  const [guardando, setGuardando] = useState(false)
  const grabadora = useRef<Grabadora | null>(null)
  const urlNueva = useRef<string>('')

  useEffect(() => () => {
    grabadora.current?.cancelar()
    if (urlNueva.current) URL.revokeObjectURL(urlNueva.current)
  }, [])

  // Cronómetro y corte automático.
  useEffect(() => {
    if (paso !== 'grabando') return
    const t = setInterval(() => setSegundos((s) => s + 1), 1000)
    return () => clearInterval(t)
  }, [paso])
  useEffect(() => {
    if (paso === 'grabando' && segundos >= MAX_SEGUNDOS) detener()
  }, [segundos, paso])

  const grabar = async () => {
    setError('')
    try {
      grabadora.current = new Grabadora()
      await grabadora.current.empezar()
      setSegundos(0)
      setPaso('grabando')
    } catch {
      setError('No pude usar el micrófono. Revisa que el headset esté conectado y permite el micrófono si Chrome lo pregunta.')
    }
  }

  const detener = async () => {
    if (!grabadora.current) return
    setPaso('procesando')
    try {
      const wav = await grabadora.current.detener()
      if (urlNueva.current) URL.revokeObjectURL(urlNueva.current)
      urlNueva.current = URL.createObjectURL(wav)
      setNueva(wav)
      setPaso('lista')
      new Audio(urlNueva.current).play()
    } catch {
      setError('La grabación salió vacía. Intenta de nuevo.')
      setPaso('inicio')
    }
  }

  const guardar = async () => {
    if (!nueva) return
    setGuardando(true)
    setError('')
    try {
      const r = await fetch(`/api/alarmas/${alarma.id}/grabacion`, {
        method: 'POST',
        headers: { 'Content-Type': 'audio/wav' },
        body: nueva,
      })
      if (!r.ok) throw new Error((await r.text()).trim())
      setTiene(true)
      alCerrar()
    } catch (e) {
      setError('No se pudo guardar: ' + (e as Error).message)
    }
    setGuardando(false)
  }

  const quitar = async () => {
    try {
      await accion(`/api/alarmas/${alarma.id}/grabacion/borrar`)
      setTiene(false)
    } catch (e) {
      setError((e as Error).message)
    }
  }

  return (
    <div className="velo">
      <div className="dialogo mi-voz" role="dialog" aria-modal>
        <h2>🎙 Tu voz para las {alarma.hora}</h2>
        <p className="ayuda">
          Graba el mensaje con tu voz. A la hora del recordatorio sonará tu grabación en lugar de la voz de la computadora.
        </p>
        <p className="guion">“{alarma.mensaje}”</p>

        {paso === 'grabando' && (
          <div className="grabando">
            <span className="punto-rojo" /> Grabando… {segundos}s / {MAX_SEGUNDOS}s
          </div>
        )}
        {paso === 'procesando' && <div className="ayuda">Preparando la grabación…</div>}
        {paso === 'lista' && urlNueva.current && (
          <audio className="reproductor" controls src={urlNueva.current} />
        )}
        {paso === 'inicio' && tiene && (
          <div className="actual">
            <span>Ahora usa <strong>tu grabación</strong> ✓</span>
            <audio className="reproductor" controls src={`/api/alarmas/${alarma.id}/grabacion?t=${Date.now()}`} />
          </div>
        )}
        {error && <div className="aviso error">{error}</div>}

        <div className="botones">
          {paso === 'inicio' && (
            <>
              <button className="boton grande" onClick={alCerrar}>Cerrar</button>
              {tiene && (
                <button className="boton grande" onClick={quitar}>Usar voz de la computadora</button>
              )}
              <button className="boton grande peligro" onClick={grabar}>● {tiene ? 'Grabar de nuevo' : 'Grabar'}</button>
            </>
          )}
          {paso === 'grabando' && (
            <button className="boton grande sugerido" onClick={detener} autoFocus>■ Detener</button>
          )}
          {paso === 'lista' && (
            <>
              <button className="boton grande" onClick={() => setPaso('inicio')}>Descartar</button>
              <button className="boton grande" onClick={grabar}>● Repetir</button>
              <button className="boton grande sugerido" onClick={guardar} disabled={guardando}>
                {guardando ? 'Guardando…' : '✓ Usar esta grabación'}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
