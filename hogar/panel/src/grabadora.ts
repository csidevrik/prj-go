// Graba del micrófono y entrega un WAV (mono, 16 bits) listo para pw-play.
// Chrome graba en WebM/Opus; aquí se decodifica y se convierte a WAV,
// normalizando el volumen para que se escuche fuerte y claro.

export class Grabadora {
  private rec?: MediaRecorder
  private trozos: Blob[] = []
  private flujo?: MediaStream

  async empezar() {
    this.flujo = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
    })
    this.trozos = []
    this.rec = new MediaRecorder(this.flujo)
    this.rec.ondataavailable = (e) => e.data.size && this.trozos.push(e.data)
    this.rec.start()
  }

  detener(): Promise<Blob> {
    return new Promise((ok, mal) => {
      if (!this.rec) return mal(new Error('No se estaba grabando'))
      this.rec.onstop = async () => {
        this.flujo?.getTracks().forEach((t) => t.stop())
        try {
          ok(await aWav(new Blob(this.trozos, { type: this.rec!.mimeType })))
        } catch (e) {
          mal(e)
        }
      }
      this.rec.stop()
    })
  }

  cancelar() {
    if (this.rec && this.rec.state !== 'inactive') this.rec.stop()
    this.flujo?.getTracks().forEach((t) => t.stop())
  }
}

async function aWav(grabado: Blob): Promise<Blob> {
  const ctx = new AudioContext()
  const audio = await ctx.decodeAudioData(await grabado.arrayBuffer())
  ctx.close()
  const tasa = audio.sampleRate

  // Mezclar a mono.
  const mono = new Float32Array(audio.length)
  for (let c = 0; c < audio.numberOfChannels; c++) {
    const d = audio.getChannelData(c)
    for (let i = 0; i < d.length; i++) mono[i] += d[i] / audio.numberOfChannels
  }
  // Normalizar: que el pico llegue a 0.95.
  let pico = 0
  for (const v of mono) pico = Math.max(pico, Math.abs(v))
  const ganancia = pico > 0.01 ? 0.95 / pico : 1

  // 0.4 s de silencio al inicio: el parlante Bluetooth tarda en "despertar".
  const silencio = Math.round(tasa * 0.4)
  const n = silencio + mono.length
  const buf = new ArrayBuffer(44 + n * 2)
  const v = new DataView(buf)
  const txt = (o: number, s: string) => [...s].forEach((ch, i) => v.setUint8(o + i, ch.charCodeAt(0)))
  txt(0, 'RIFF')
  v.setUint32(4, 36 + n * 2, true)
  txt(8, 'WAVE')
  txt(12, 'fmt ')
  v.setUint32(16, 16, true)
  v.setUint16(20, 1, true) // PCM
  v.setUint16(22, 1, true) // mono
  v.setUint32(24, tasa, true)
  v.setUint32(28, tasa * 2, true)
  v.setUint16(32, 2, true)
  v.setUint16(34, 16, true)
  txt(36, 'data')
  v.setUint32(40, n * 2, true)
  for (let i = 0; i < mono.length; i++) {
    const s = Math.max(-1, Math.min(1, mono[i] * ganancia))
    v.setInt16(44 + (silencio + i) * 2, s < 0 ? s * 0x8000 : s * 0x7fff, true)
  }
  return new Blob([buf], { type: 'audio/wav' })
}
