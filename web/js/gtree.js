// Formato .gtree: zip sin cifrar con gtree.json y documentos/<archivo>.
;(() => {
  const crcTable = new Uint32Array(256).map((_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0 })
  const crc32 = (bytes) => { let c = 0xffffffff; for (let i = 0; i < bytes.length; i++) c = crcTable[(c ^ bytes[i]) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0 }
  const encoder = new TextEncoder()
  const decoder = new TextDecoder()

  // files: [{ name, data: Uint8Array }] -> Blob (zip sin compresión)
  function zip(files) {
    const parts = []
    const central = []
    let offset = 0
    for (const file of files) {
      const name = encoder.encode(file.name)
      const crc = crc32(file.data)
      const local = new DataView(new ArrayBuffer(30))
      local.setUint32(0, 0x04034b50, true); local.setUint16(4, 20, true); local.setUint16(6, 0x0800, true)
      local.setUint32(14, crc, true); local.setUint32(18, file.data.length, true); local.setUint32(22, file.data.length, true); local.setUint16(26, name.length, true)
      parts.push(local.buffer, name, file.data)
      const entry = new DataView(new ArrayBuffer(46))
      entry.setUint32(0, 0x02014b50, true); entry.setUint16(4, 20, true); entry.setUint16(6, 20, true); entry.setUint16(8, 0x0800, true)
      entry.setUint32(16, crc, true); entry.setUint32(20, file.data.length, true); entry.setUint32(24, file.data.length, true); entry.setUint16(28, name.length, true); entry.setUint32(42, offset, true)
      central.push(entry.buffer, name)
      offset += 30 + name.length + file.data.length
    }
    const centralSize = central.reduce((sum, p) => sum + p.byteLength, 0)
    const end = new DataView(new ArrayBuffer(22))
    end.setUint32(0, 0x06054b50, true); end.setUint16(8, files.length, true); end.setUint16(10, files.length, true); end.setUint32(12, centralSize, true); end.setUint32(16, offset, true)
    return new Blob([...parts, ...central, end.buffer], { type: 'application/zip' })
  }

  async function inflate(bytes) {
    const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('deflate-raw'))
    return new Uint8Array(await new Response(stream).arrayBuffer())
  }

  // Devuelve Map nombre -> () => Promise<Uint8Array>
  function unzip(buffer) {
    const bytes = new Uint8Array(buffer)
    const view = new DataView(buffer)
    let eocd = -1
    for (let i = bytes.length - 22; i >= Math.max(0, bytes.length - 65557); i--) if (view.getUint32(i, true) === 0x06054b50) { eocd = i; break }
    if (eocd < 0) throw new Error('El archivo no es un .gtree válido')
    const count = view.getUint16(eocd + 10, true)
    let pos = view.getUint32(eocd + 16, true)
    const entries = new Map()
    for (let n = 0; n < count; n++) {
      if (view.getUint32(pos, true) !== 0x02014b50) throw new Error('El archivo no es un .gtree válido')
      const method = view.getUint16(pos + 10, true)
      const size = view.getUint32(pos + 20, true)
      const nameLen = view.getUint16(pos + 28, true)
      const extraLen = view.getUint16(pos + 30, true)
      const commentLen = view.getUint16(pos + 32, true)
      const localPos = view.getUint32(pos + 42, true)
      const name = decoder.decode(bytes.subarray(pos + 46, pos + 46 + nameLen))
      entries.set(name, async () => {
        const start = localPos + 30 + view.getUint16(localPos + 26, true) + view.getUint16(localPos + 28, true)
        const raw = bytes.subarray(start, start + size)
        if (method === 0) return raw
        if (method === 8) return inflate(raw)
        throw new Error('Compresión no soportada en el .gtree')
      })
      pos += 46 + nameLen + extraLen + commentLen
    }
    return entries
  }

  window.GTZip = { zip, unzip, encoder, decoder }
})()
