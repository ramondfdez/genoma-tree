const MIME = { '.pdf': 'application/pdf', '.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg', '.webp': 'image/webp', '.gif': 'image/gif', '.txt': 'text/plain' }
// Los blobs sin tipo se abren como texto en el navegador; se les fuerza el MIME según la extensión.
function typedBlob(blob, name) {
  const type = MIME[(String(name).match(/\.[^.]+$/) || [''])[0].toLowerCase()]
  return type && blob.type !== type ? new Blob([blob], { type }) : blob
}
// Capa de datos: HttpStore (servidor self-hosted) o LocalStore (IndexedDB, sin servidor).
;(() => {
  const PERSON_FIELDS = ['nombre', 'apellidos', 'genero', 'nacimiento', 'fallecimiento', 'lugarNacimiento', 'certificadoNacimiento', 'notas']
  const DOC_TYPES = ['nacimiento', 'bautismo', 'matrimonio', 'defuncion', 'militar', 'censo', 'otro']
  const DOC_EXT = ['.pdf', '.jpg', '.jpeg', '.png', '.webp', '.gif', '.tif', '.tiff', '.txt']
  const MAX_DOC = 25 * 1024 * 1024
  const { zip, unzip, encoder, decoder } = window.GTZip

  async function jsonOrThrow(response, fallback) {
    const result = await response.json().catch(() => ({}))
    if (!response.ok) throw new Error(result.error || fallback)
    return result
  }

  function download(blob, name) {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(blob)
    link.download = name
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 10000)
  }

  class HttpStore {
    constructor(user, trees) {
      this.mode = 'http'; this.user = user; this.polls = true
      this.trees = trees
      const saved = Number(localStorage.getItem('gt_arbol'))
      this.current = trees.find((t) => t.id === saved) || trees[0]
      this.treeName = this.current?.nombre || 'Mi árbol'
      this.canTransfer = Boolean(this.current?.gestionar)
    }
    url(path, params = {}) {
      const query = new URLSearchParams(params)
      if (this.current) query.set('arbol', this.current.id)
      return `${path}?${query}`
    }
    setTree(id) { localStorage.setItem('gt_arbol', String(id)) }
    async load() {
      if (!this.current) throw new Error('No tienes acceso a ningún árbol. Pide a un administrador que te comparta uno.')
      const response = await fetch(this.url('./familia.json', { actualizado: Date.now() }), { cache: 'no-store' })
      if (!response.ok) throw new Error(`HTTP ${response.status}`)
      return response.json()
    }
    async saveTree(method, payload) {
      await jsonOrThrow(await fetch(this.url('./api/familia'), { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) }), 'No se pudieron guardar los datos')
    }
    async deletePerson(personId) {
      await jsonOrThrow(await fetch(this.url('./api/familia', { personId }), { method: 'DELETE' }), 'No se pudo borrar la persona')
    }
    async addDocument(personId, tipo, file) {
      await jsonOrThrow(await fetch(this.url('./api/documentos', { personId, tipo, nombre: file.name }), { method: 'POST', body: file }), 'No se pudo completar la operación')
    }
    async removeDocument(personId, docId) {
      await jsonOrThrow(await fetch(this.url('./api/documentos', { personId, docId }), { method: 'DELETE' }), 'No se pudo completar la operación')
    }
    documentUrl(doc) { return this.url(`./documentos/${doc.archivo.split('/').map(encodeURIComponent).join('/')}`) }
    async openDocument(doc) { window.open(this.documentUrl(doc), '_blank', 'noopener') }
    async exportFile() {
      const response = await fetch(this.url('./api/exportar'))
      if (!response.ok) throw new Error('No se pudo exportar')
      download(await response.blob(), `genoma-tree-${new Date().toISOString().slice(0, 10)}.gtree`)
    }
    async importFile(file) {
      await jsonOrThrow(await fetch(this.url('./api/importar'), { method: 'POST', body: file }), 'No se pudo importar')
    }
  }

  const idb = (() => {
    let opened
    const open = () => opened ||= new Promise((resolve, reject) => {
      const request = indexedDB.open('genoma-tree', 1)
      request.onupgradeneeded = () => { request.result.createObjectStore('meta'); request.result.createObjectStore('docs') }
      request.onsuccess = () => resolve(request.result)
      request.onerror = () => reject(request.error)
    })
    const run = async (store, mode, fn) => {
      const db = await open()
      return new Promise((resolve, reject) => {
        const tx = db.transaction(store, mode)
        const request = fn(tx.objectStore(store))
        tx.oncomplete = () => resolve(request?.result)
        tx.onerror = tx.onabort = () => reject(tx.error)
      })
    }
    return {
      get: (store, key) => run(store, 'readonly', (s) => s.get(key)),
      put: (store, key, value) => run(store, 'readwrite', (s) => s.put(value, key)),
      del: (store, key) => run(store, 'readwrite', (s) => s.delete(key)),
      clear: (store) => run(store, 'readwrite', (s) => s.clear()),
    }
  })()

  const cleanPerson = (input, extra = []) => {
    const person = {}
    for (const field of [...PERSON_FIELDS, ...extra]) {
      if (!(field in input)) continue
      let value = input[field]
      if (typeof value === 'string') value = value.trim() || null
      person[field] = value
    }
    return person
  }
  const randomId = () => [...crypto.getRandomValues(new Uint8Array(5))].map((b) => b.toString(16).padStart(2, '0')).join('')

  class LocalStore {
    constructor() { this.mode = 'local'; this.canTransfer = true; this.polls = false; this.treeName = 'Mi familia'; this.trees = [] }
    async tree() {
      let tree = await idb.get('meta', 'tree')
      if (!tree) {
        const seed = await fetch('./familia.json').then((r) => (r.ok ? r.json() : null)).catch(() => null)
        tree = { personas: seed?.personas || [], familias: seed?.familias || [] }
        await idb.put('meta', 'tree', tree)
        if (tree.personas.length) await idb.put('meta', 'demo', true)
      }
      return tree
    }
    async isDemo() {
      if (await idb.get('meta', 'demo')) return true
      // Instalaciones previas al indicador: el árbol sin tocar coincide con el de ejemplo.
      const seed = await fetch('./familia.json').then((r) => (r.ok ? r.json() : null)).catch(() => null)
      const tree = await this.tree()
      return Boolean(seed?.personas?.length) && JSON.stringify(tree.personas) === JSON.stringify(seed.personas)
    }
    async clear() {
      await idb.clear('docs')
      await idb.put('meta', 'tree', { personas: [], familias: [] })
      await idb.del('meta', 'demo')
    }
    async load() { return structuredClone(await this.tree()) }
    async saveTree(method, payload) {
      const tree = await this.tree()
      const find = (id) => tree.personas.find((p) => p.id === id)
      const familyOf = (id) => tree.familias.find((f) => f.hijos.includes(id))
      if (method === 'PUT' && payload.personId && payload.person) {
        const person = find(payload.personId)
        if (!person) throw new Error('Persona no encontrada')
        const input = payload.person
        for (const [field, value] of Object.entries(cleanPerson(input))) { if (value === null) delete person[field]; else person[field] = value }
        const family = tree.familias.find((f) => f.padres.includes(person.id))
        if (family) {
          for (const field of ['matrimonio', 'lugarMatrimonio']) {
            if (field in input) { const value = String(input[field] ?? '').trim(); if (value) family[field] = value; else delete family[field] }
          }
        }
      } else if (payload.root) {
        if (tree.personas.length) throw new Error('El árbol ya tiene personas')
        tree.personas.push({ id: '1', ...cleanPerson(payload.root, ['rol']), rol: 'yo' })
      } else if (payload.parentId && payload.person) {
        const parent = find(payload.parentId)
        if (!parent) throw new Error('Persona no encontrada')
        let family = tree.familias.find((f) => f.padres.includes(parent.id))
        if (!family) tree.familias.push(family = { padres: [parent.id], hijos: [] })
        let n = 1
        while (find(`${parent.id}c${n}`)) n++
        const id = `${parent.id}c${n}`
        tree.personas.push({ id, ...cleanPerson(payload.person, ['rol']) })
        family.hijos.push(id)
      } else if (payload.siblingId && payload.person) {
        const sibling = find(payload.siblingId)
        if (!sibling) throw new Error('Persona no encontrada')
        let family = familyOf(sibling.id)
        if (!family) tree.familias.push(family = { padres: [], hijos: [sibling.id] })
        let n = 1
        while (find(`${sibling.id}h${n}`)) n++
        const id = `${sibling.id}h${n}`
        tree.personas.push({ id, ...cleanPerson(payload.person, ['rol']) })
        family.hijos.push(id)
      } else if (payload.childId && payload.parent) {
        const child = find(payload.childId)
        if (!child) throw new Error('Persona no encontrada')
        let family = familyOf(child.id)
        if (family && family.padres.length >= 2) throw new Error('Esta persona ya tiene dos padres registrados')
        let highest = 0
        for (const { id } of tree.personas) {
          const rest = id.startsWith(child.id) ? id.slice(child.id.length) : ''
          if (/^\d+$/.test(rest) && Number(rest) > highest) highest = Number(rest)
        }
        const id = `${child.id}${highest + 1}`
        tree.personas.push({ id, ...cleanPerson(payload.parent, ['rol']) })
        if (!family) tree.familias.push(family = { padres: [], hijos: [child.id] })
        family.padres.push(id)
      } else {
        throw new Error('Petición no válida')
      }
      await idb.put('meta', 'tree', tree)
    }
    async deletePerson(personId) {
      const tree = await this.tree()
      const person = tree.personas.find((p) => p.id === personId)
      if (!person) throw new Error('Persona no encontrada')
      if (tree.familias.some((f) => f.padres.length && f.hijos.length === 1 && f.hijos[0] === personId)) throw new Error('Esta persona tiene padres registrados; elimina primero a sus padres')
      for (const doc of person.documentos || []) await idb.del('docs', doc.archivo)
      tree.personas = tree.personas.filter((p) => p.id !== personId)
      for (const family of tree.familias) {
        family.padres = family.padres.filter((id) => id !== personId)
        family.hijos = family.hijos.filter((id) => id !== personId)
      }
      tree.familias = tree.familias.filter((f) => f.padres.length || f.hijos.length)
      await idb.put('meta', 'tree', tree)
    }
    async addDocument(personId, tipo, file) {
      const tree = await this.tree()
      const person = tree.personas.find((p) => p.id === personId)
      if (!person) throw new Error('Persona no encontrada')
      const name = file.name.split(/[\\/]/).pop() || 'documento'
      const ext = (name.match(/\.[^.]+$/) || [''])[0].toLowerCase()
      if (!DOC_EXT.includes(ext)) throw new Error('Formato no admitido. Usa PDF, imagen o texto')
      if (!file.size || file.size > MAX_DOC) throw new Error('El archivo debe pesar entre 1 byte y 25 MB')
      const id = randomId()
      const stem = name.slice(0, name.length - ext.length).replace(/[^A-Za-z0-9._-]/g, '_').slice(0, 60) || 'documento'
      const archivo = `${personId.replace(/[^A-Za-z0-9_-]/g, '_')}/${id}-${stem}${ext}`
      await idb.put('docs', archivo, file)
      ;(person.documentos ||= []).push({ id, tipo: DOC_TYPES.includes(tipo) ? tipo : 'otro', nombre: name, archivo, tamano: file.size })
      await idb.put('meta', 'tree', tree)
    }
    async removeDocument(personId, docId) {
      const tree = await this.tree()
      const person = tree.personas.find((p) => p.id === personId)
      const doc = person?.documentos?.find((d) => d.id === docId)
      if (!doc) throw new Error('Documento no encontrado')
      person.documentos = person.documentos.filter((d) => d.id !== docId)
      if (!person.documentos.length) delete person.documentos
      await idb.del('docs', doc.archivo)
      await idb.put('meta', 'tree', tree)
    }
    documentUrl() { return '#' }
    async openDocument(doc) {
      const blob = await idb.get('docs', doc.archivo)
      if (!blob) throw new Error('El archivo no está en este dispositivo')
      window.open(URL.createObjectURL(typedBlob(blob, doc.archivo)), '_blank')
    }
    async exportFile() {
      const tree = await this.tree()
      const files = []
      for (const person of tree.personas) {
        for (const doc of person.documentos || []) {
          const blob = await idb.get('docs', doc.archivo)
          if (blob) files.push({ name: `documentos/${doc.archivo}`, data: new Uint8Array(await blob.arrayBuffer()) })
        }
      }
      const manifest = { formato: 'gtree', version: 1, exportado: new Date().toISOString(), personas: tree.personas, familias: tree.familias }
      files.unshift({ name: 'gtree.json', data: encoder.encode(JSON.stringify(manifest, null, 1)) })
      download(zip(files), `genoma-tree-${new Date().toISOString().slice(0, 10)}.gtree`)
    }
    async importFile(file) {
      const buffer = await file.arrayBuffer()
      const isJson = decoder.decode(new Uint8Array(buffer, 0, Math.min(buffer.byteLength, 16))).trimStart().startsWith('{')
      const entries = isJson ? new Map() : unzip(buffer)
      if (!isJson && !entries.has('gtree.json')) throw new Error('Falta gtree.json en el archivo')
      const manifest = JSON.parse(decoder.decode(isJson ? new Uint8Array(buffer) : await entries.get('gtree.json')()))
      if (isJson) manifest.formato = 'gtree'
      if (manifest.formato !== 'gtree' || !Array.isArray(manifest.personas) || !Array.isArray(manifest.familias)) throw new Error('El archivo no es válido')
      if (manifest.version > 1) throw new Error('El archivo es de una versión más reciente')
      const ids = new Set(manifest.personas.map((p) => p.id))
      if (ids.size !== manifest.personas.length || ids.has(undefined)) throw new Error('Hay personas sin id o con id repetido')
      for (const family of manifest.familias) for (const id of [...family.padres, ...family.hijos]) if (!ids.has(id)) throw new Error(`Una familia referencia la persona inexistente ${id}`)
      const blobs = new Map()
      for (const person of manifest.personas) {
        const kept = []
        for (const doc of person.documentos || []) {
          const entry = entries.get(`documentos/${doc.archivo}`)
          const ext = (String(doc.archivo).match(/\.[^.]+$/) || [''])[0].toLowerCase()
          if (!entry || !DOC_EXT.includes(ext) || String(doc.archivo).includes('..') || String(doc.archivo).startsWith('/')) continue
          blobs.set(doc.archivo, typedBlob(new Blob([await entry()]), doc.archivo))
          kept.push({ id: doc.id, tipo: DOC_TYPES.includes(doc.tipo) ? doc.tipo : 'otro', nombre: doc.nombre, archivo: doc.archivo, tamano: blobs.get(doc.archivo).size })
        }
        if (kept.length) person.documentos = kept; else delete person.documentos
      }
      await idb.clear('docs')
      for (const [name, blob] of blobs) await idb.put('docs', name, blob)
      await idb.put('meta', 'tree', { personas: manifest.personas, familias: manifest.familias })
      await idb.del('meta', 'demo')
    }
  }

  async function create() {
    if (!window.Capacitor) {
      try {
        const response = await fetch('./api/sesion')
        if (response.status === 401) { location.href = './login.html'; return new Promise(() => {}) }
        if (response.ok && (response.headers.get('content-type') || '').includes('json')) {
          const user = await response.json()
          const trees = await fetch('./api/arboles').then((r) => (r.ok ? r.json() : []))
          return new HttpStore(user, trees)
        }
      } catch { /* sin servidor: modo local */ }
    }
    return new LocalStore()
  }

  window.GTStore = { create }
})()
