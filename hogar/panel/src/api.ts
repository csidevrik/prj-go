// Lo que devuelve GET /api/estado (ver panel.go).
export interface Capitulo {
  capitulo: number
  titulo: string
  visto: boolean
  actual: boolean
}

export interface Alarma {
  id: string
  hora: string
  mensaje: string
  dias: number[] | null // 0=domingo … 6=sábado; vacío = todos los días
  activa: boolean
  insistir: boolean
  sin_luz: boolean
  grabacion: boolean
  timbre: string // "" = el de siempre, "ninguno" = sin sonido previo
}

export interface Timbre {
  id: string
  nombre: string
  propio: boolean
}

export async function leerTimbres(): Promise<Timbre[]> {
  const r = await fetch('/api/timbres')
  return r.ok ? r.json() : []
}

export interface AlarmaSonando {
  id: string
  mensaje: string
  desde: string
  luz: boolean
  color: string
  luz_segundos: number
  aviso: number
  ultimo_aviso: string
}

// Otros programas (ver programas.go): "en_orden" (La Voz Kids) o "noticiero".
export interface Programa {
  id: string
  nombre: string
  icono: string
  tipo: 'en_orden' | 'noticiero'
  partes?: { titulo: string; total: number; vista: boolean; actual: boolean }[]
  parte: number
  video: number
  seguir: boolean
  fin: boolean
  emisiones?: { id: string; nombre: string; fecha: string; visto: boolean; empezada: boolean }[]
}

export interface Estado {
  nombre: string
  serie: {
    nombre: string
    estado: 'seguir' | 'empezar' | 'fin' | 'vacio'
    capitulo: number
    titulo: string
    total: number
    capitulos: Capitulo[] | null
  }
  musica: { titulo: string }
  programas: Programa[] | null
  parlante: { nombre: string; conectado: boolean }
  apagado: { hora: string; dia: string } | null
  alarma: AlarmaSonando | null
  alarmas: Alarma[]
  musica_panel: {
    titulo: string
    artistas: { id: string; nombre: string; canciones: number }[]
    lista_cuenta: boolean
  }
}

export async function leerEstado(): Promise<Estado> {
  const r = await fetch('/api/estado', { cache: 'no-store' })
  if (!r.ok) throw new Error(await r.text())
  return r.json()
}

export async function leerAlarmaSonando(): Promise<AlarmaSonando | null> {
  const r = await fetch('/api/alarma', { cache: 'no-store' })
  if (!r.ok) return null
  return r.json()
}

export async function accion(ruta: string, cuerpo?: unknown): Promise<void> {
  const r = await fetch(ruta, {
    method: 'POST',
    headers: cuerpo ? { 'Content-Type': 'application/json' } : undefined,
    body: cuerpo ? JSON.stringify(cuerpo) : undefined,
  })
  if (!r.ok) throw new Error((await r.text()).trim() || r.statusText)
}

export const NOMBRES_DIAS = ['Dom', 'Lun', 'Mar', 'Mié', 'Jue', 'Vie', 'Sáb']

export function textoDias(d: number[] | null) {
  if (!d || d.length === 0 || d.length === 7) return 'Todos los días'
  return d.map((x) => NOMBRES_DIAS[x]).join(', ')
}

const DIAS_LARGOS = ['domingo', 'lunes', 'martes', 'miércoles', 'jueves', 'viernes', 'sábado']

// "2026-11-27" → "Hoy" / "Ayer" / "El jueves 27"
export function diaNoticiero(fecha: string, hoy = new Date()) {
  const [a, m, d] = fecha.split('-').map(Number)
  const f = new Date(a, m - 1, d)
  const h = new Date(hoy.getFullYear(), hoy.getMonth(), hoy.getDate())
  const dias = Math.round((h.getTime() - f.getTime()) / 86_400_000)
  if (dias === 0) return 'Hoy'
  if (dias === 1) return 'Ayer'
  if (dias > 1 && dias < 7) return `El ${DIAS_LARGOS[f.getDay()]} ${d}`
  return `${d}/${m}`
}
