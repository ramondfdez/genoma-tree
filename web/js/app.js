const nativeFetch = window.fetch.bind(window)
window.fetch = async (...args) => {
  const response = await nativeFetch(...args)
  if (response.status === 401) location.href = './login.html'
  return response
}
let store
const state = {
  people: [],
  families: [],
  selectedId: null,
  scale: 0.82,
  pan: { x: 0, y: 0 },
  dragging: false,
  dragStart: null,
  lastSignature: '',
  expanded: new Set(),
  siblingsOpen: new Set(),
  childrenOpen: new Set()
}

const layout = { rows: 40, generationGap: 200 }
const $ = (selector) => document.querySelector(selector)
const ACTION_ICONS = { up: 'M6 15l6-6 6 6', down: 'M6 9l6 6 6-6', left: 'M15 6l-6 6 6 6', right: 'M9 6l6 6-6 6', plus: 'M12 5v14M5 12h14' }
const actionIcon = (path, width = 2.3) => `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${path}"/></svg>`
const icon = (name) => ({ plus: '+', minus: '−', target: '⌖', close: '×', arrow: '→', download: '↓', up: '⌃', down: '⌄' }[name] || '')

$('#app').innerHTML = `
  <header class="topbar"><div class="brand"><span class="brand-mark">✣</span><span>genoma<span class="brand-dot">.</span>tree</span></div><div class="top-actions"><button class="icon-button" id="searchButton" type="button" title="Buscar persona (/)" aria-label="Buscar persona"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg></button><select class="tree-select" id="treeSelect" aria-label="Árbol" hidden></select><div class="menu-wrap"><button class="icon-button" id="dataButton" type="button" title="Exportar e importar" aria-label="Exportar e importar" aria-haspopup="true" aria-expanded="false"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v11M7.5 10.5 12 15l4.5-4.5M5 19h14"/></svg></button><div class="data-menu" id="dataMenu" hidden><button type="button" id="exportImageButton">Descargar imagen (PNG)</button><span class="menu-sep" data-transfer></span><button type="button" id="exportButton" data-transfer title="Copia completa con documentos (.gtree)">Exportar copia (.gtree)</button><label id="importLabel" data-transfer title="Reemplazar los datos con un .gtree o familia.json">Importar copia<input type="file" id="importInput" accept=".gtree,.zip,.json,application/json" hidden></label></div></div><a class="avatar-button" id="accountLink" href="./cuenta.html" title="Mi cuenta" hidden>GT</a></div></header>
  <main class="workspace"><div class="demo-banner" id="demoBanner" hidden><span class="demo-tag">EJEMPLO</span><span class="demo-text">Este es un árbol de muestra. Bórralo para empezar el tuyo.</span><button class="demo-clear" id="demoClear" type="button"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/></svg>Empezar desde cero</button></div><section class="tree-panel"><div class="tree-heading"><div class="tree-heading-title"><h1 id="treeTitle"><span></span><em></em></h1><span class="tree-count" id="treeCount"></span></div><div class="tree-heading-info"><div class="tree-stats"><div><strong id="peopleCount">0</strong><span>personas</span></div><div><strong id="generationCount">0</strong><span>generaciones</span></div></div><span class="tree-hint">Arrastra para explorar · rueda para zoom</span></div></div><div class="canvas-viewport" id="viewport"><div class="canvas-grid"></div><div class="tree-canvas" id="treeCanvas"><svg id="connections" aria-hidden="true"></svg><div id="nodes"></div></div><div class="canvas-controls"><button id="zoomIn" title="Acercar" aria-label="Acercar"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5v14M5 12h14"/></svg></button><button id="zoomOut" title="Alejar" aria-label="Alejar"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/></svg></button><button id="resetView" title="Encuadrar el árbol" aria-label="Encuadrar el árbol"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9V5a1 1 0 0 1 1-1h4M15 4h4a1 1 0 0 1 1 1v4M20 15v4a1 1 0 0 1-1 1h-4M9 20H5a1 1 0 0 1-1-1v-4"/></svg></button><button id="expandAll" title="Abrir todo el árbol" aria-label="Abrir todo el árbol"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M7 8l5-5 5 5M7 16l5 5 5-5"/></svg></button><button id="collapseAll" title="Colapsar el árbol" aria-label="Colapsar el árbol"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M7 4l5 5 5-5M7 20l5-5 5 5"/></svg></button><span id="zoomLabel" hidden></span></div><div class="empty-state" id="emptyState" hidden><h2>Empieza tu árbol</h2><p>Añade a la primera persona (normalmente, tú) y ve construyendo hacia atrás.</p><button class="button-primary" id="emptyStart" type="button">+ Añadir primera persona</button><label class="empty-import">o importa un <code>familia.json</code> / <code>.gtree</code><input type="file" id="emptyImportInput" accept=".gtree,.zip,.json,application/json" hidden></label></div></div></section></main>
  <aside class="detail-panel" id="detailPanel"></aside><div class="search-panel" id="searchPanel" hidden><input id="searchInput" type="search" placeholder="Buscar persona o lugar…" autocomplete="off" aria-label="Buscar persona"><ul id="searchResults"></ul></div><div class="person-menu" id="personMenu" role="menu" hidden></div><div class="load-error" id="loadError"></div>
  <div class="modal-backdrop" id="parentModal" aria-hidden="true"><form class="parent-form" id="parentForm"><button type="button" class="close-panel" id="closeParentModal" title="Cerrar">${icon('close')}</button><p class="eyebrow">DATOS FAMILIARES</p><h2 id="parentFormTitle">Añadir padre o madre</h2><p class="form-help" id="parentFormHelp"></p><label>Nombre<input name="nombre" required maxlength="60" autocomplete="given-name"></label><label>Apellidos<input name="apellidos" required maxlength="100" autocomplete="family-name"></label><label>Género<select name="genero"><option value="M">Hombre</option><option value="F">Mujer</option><option value="O">Otro</option></select></label><div class="form-row"><label>Fecha de nacimiento<input name="nacimiento" type="date"></label><label>Fecha de fallecimiento<input name="fallecimiento" type="date"></label></div><label>Lugar de nacimiento<input name="lugarNacimiento" maxlength="120" autocomplete="off"></label><div class="marriage-fields" id="marriageFields" hidden><p class="marriage-title" id="marriageTitle">Matrimonio</p><div class="form-row"><label>Fecha de matrimonio<input name="matrimonio" type="date"></label><label>Lugar de matrimonio<input name="lugarMatrimonio" maxlength="120" autocomplete="off"></label></div></div><label>Certificado de nacimiento<select name="certificadoNacimiento"><option value="no_solicitado">No solicitado</option><option value="en_proceso">En proceso</option><option value="solicitado">Solicitado</option></select></label><label>Notas<textarea name="notas" rows="3" maxlength="300"></textarea></label><div class="form-actions"><button type="button" class="button-secondary" id="cancelParent">Cancelar</button><button class="button-primary" id="parentSubmit" type="submit">Guardar familiar</button></div><p class="form-error" id="parentFormError"></p></form></div>
`

function getPerson(id) { return state.people.find((person) => person.id === id) }
function fullName(person) { return `${person.nombre} ${person.apellidos}` }
function familyParents(id) { return [...new Set(state.families.filter((family) => family.hijos.includes(id)).flatMap((family) => family.padres))] }
function familyChildren(id) { return [...new Set(state.families.filter((family) => family.padres.includes(id)).flatMap((family) => family.hijos))] }
function siblingsOf(id) {
  const family = state.families.find((item) => item.hijos.includes(id))
  return family ? family.hijos.filter((siblingId) => siblingId !== id) : []
}
function levelOf(id) { return levelWithin(id, new Set()) ?? 0 }
function levelWithin(id, seen) {
  const distance = ancestorDistance(id)
  if (distance !== null) return distance
  const sibling = siblingsOf(id).map(ancestorDistance).find((value) => value !== null)
  if (sibling !== undefined) return sibling
  seen.add(id)
  for (const parentId of familyParents(id)) {
    if (seen.has(parentId)) continue
    const level = levelWithin(parentId, seen)
    if (level !== null) return level - 1
  }
  return null
}
function isAncestorSibling(id) { return siblingsOf(id).some((siblingId) => ancestorDistance(siblingId) !== null) }
function rootPerson() { return state.people.find((person) => person.rol === 'yo') || state.people[0] }
function visiblePeople() {
  const visible = new Set()
  const visit = (id, depth) => {
    if (visible.has(id)) return
    visible.add(id)
    if (depth >= 2 && !state.expanded.has(id)) return
    familyParents(id).forEach((parentId) => visit(parentId, depth + 1))
  }
  const root = rootPerson()
  if (root) visit(root.id, 0)
  ;[...visible].forEach((id) => {
    if (root && (id === root.id || state.siblingsOpen.has(id))) siblingsOf(id).forEach((siblingId) => visible.add(siblingId))
  })
  const reveal = (id) => {
    familyChildren(id).forEach((childId) => {
      if (visible.has(childId)) return
      visible.add(childId)
      if (descendantDistance(childId) !== null || state.childrenOpen.has(childId)) reveal(childId)
    })
  }
  if (root) reveal(root.id)
  ;[...visible].forEach((id) => { if (state.childrenOpen.has(id)) reveal(id) })
  return state.people.filter((person) => visible.has(person.id))
}
function descendantDistance(id) {
  const root = rootPerson()
  if (!root) return null
  let level = [root.id]
  const visited = new Set(level)
  for (let distance = 1; level.length; distance++) {
    level = [...new Set(level.flatMap(familyChildren))].filter((childId) => !visited.has(childId))
    level.forEach((childId) => visited.add(childId))
    if (level.includes(id)) return distance
  }
  return null
}
function ancestorDistance(id) {
  const root = rootPerson()
  if (!root) return null
  const queue = [{ id: root.id, distance: 0 }]
  const visited = new Set()
  while (queue.length) {
    const current = queue.shift()
    if (visited.has(current.id)) continue
    visited.add(current.id)
    if (current.id === id) return current.distance
    familyParents(current.id).forEach((parentId) => queue.push({ id: parentId, distance: current.distance + 1 }))
  }
  return null
}
function roleForPerson(person) {
  const distance = ancestorDistance(person.id)
  if (distance === 0) return person.rol || 'familiar'
  const down = descendantDistance(person.id)
  if (distance === null && down !== null) {
    const feminine = person.genero === 'F'
    return down === 1 ? (feminine ? 'hija' : 'hijo') : down === 2 ? (feminine ? 'nieta' : 'nieto') : down === 3 ? (feminine ? 'bisnieta' : 'bisnieto') : 'descendiente'
  }
  if (distance === null) {
    const level = levelOf(person.id)
    const feminine = person.genero === 'F'
    if (!isAncestorSibling(person.id)) return level === 0 ? (feminine ? 'prima' : 'primo') : 'familiar'
    if (level === 0) return feminine ? 'hermana' : 'hermano'
    if (level === 1) return feminine ? 'tía' : 'tío'
    return feminine ? 'tía abuela' : 'tío abuelo'
  }
  const masculineNames = ['familiar', 'padre', 'abuelo', 'bisabuelo', 'tatarabuelo', 'trastatarabuelo']
  const feminineNames = ['familiar', 'madre', 'abuela', 'bisabuela', 'tatarabuela', 'trastatarabuela']
  const names = person.genero === 'F' ? feminineNames : masculineNames
  const name = names[Math.min(distance, names.length - 1)]
  return name
}
function years(person) {
  const birth = person.nacimiento && !['X', '1X'].includes(person.nacimiento) ? new Date(`${person.nacimiento}T00:00:00`).getFullYear() : '?'
  const death = person.fallecimiento ? (['X', '1X'].includes(person.fallecimiento) ? '?' : new Date(`${person.fallecimiento}T00:00:00`).getFullYear()) : 'presente'
  return `${birth} - ${death}`
}
function fullDate(value) {
  if (!value || ['X', '1X'].includes(value)) return 'Fecha desconocida'
  const date = new Date(`${value}T00:00:00`)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString('es-ES', { day: 'numeric', month: 'long', year: 'numeric' })
}
function ageLabel(person) {
  if (!person.nacimiento || ['X', '1X'].includes(person.nacimiento)) return 'Edad desconocida'
  const birth = new Date(`${person.nacimiento}T00:00:00`)
  const end = person.fallecimiento && !['X', '1X'].includes(person.fallecimiento) ? new Date(`${person.fallecimiento}T00:00:00`) : new Date()
  if (Number.isNaN(birth.getTime()) || Number.isNaN(end.getTime())) return 'Edad desconocida'
  let age = end.getFullYear() - birth.getFullYear()
  const birthdayPassed = end.getMonth() > birth.getMonth() || (end.getMonth() === birth.getMonth() && end.getDate() >= birth.getDate())
  if (!birthdayPassed) age -= 1
  return `${Math.max(age, 0)} años`
}
function initials(person) { return `${person.nombre?.[0] || ''}${person.apellidos?.split(' ')[0]?.[0] || ''}` }
function certificateStatus(person) {
  const status = person.certificadoNacimiento || 'no_solicitado'
  if (['solicitado', 'si', 'sí'].includes(status)) return { className: 'is-requested', icon: '✓', label: 'Certificado de nacimiento solicitado' }
  if (['en_proceso', 'proceso'].includes(status)) return { className: 'is-pending', icon: '…', label: 'Certificado de nacimiento en proceso' }
  return { className: 'is-not-requested', icon: '×', label: 'Certificado de nacimiento no solicitado' }
}
function lifeYears(person) {
  const year = (value) => (String(value || '').match(/^\d{3,4}/) || [''])[0]
  const born = year(person.nacimiento)
  const died = year(person.fallecimiento)
  if (died) return `${born || '?'} – ${died}`
  return born
}
function avatar(person) {
  const feminine = person.genero === 'F'
  const skinTone = feminine ? '#f6d1b1' : '#f0bb8f'
  const hair = feminine ? '<path d="M10 20C9 10 15 5 25 5s16 5 15 15H10Z" fill="#5f4b43"/><path d="M10 19v17c-4 0-6-3-6-7s2-8 6-10m30 0c4 2 6 6 6 10s-2 7-6 7V19" fill="#5f4b43"/>' : '<path d="M10 22C9 10 15 5 25 5s16 5 15 17H10Z" fill="#3e4a4e"/>'
  return `<span class="avatar avatar-${(person.genero || 'O').toLowerCase()}"><svg viewBox="0 0 50 50" aria-hidden="true"><circle cx="25" cy="26" r="14" fill="${skinTone}"/>${hair}<circle cx="20" cy="25" r="1.5" fill="#263c4a"/><circle cx="30" cy="25" r="1.5" fill="#263c4a"/><path d="M21 32c2 2 6 2 8 0" fill="none" stroke="#b86c5e" stroke-width="1.5" stroke-linecap="round"/><path d="M11 48c1-9 7-13 14-13s13 4 14 13" fill="${feminine ? '#d88975' : '#6e9f9b'}"/></svg><span class="avatar-initials">${initials(person)}</span></span>`
}
function relationLink(id) {
  const person = getPerson(id)
  return person ? `<button class="relation-link" data-id="${id}">${fullName(person)} <span>${icon('arrow')}</span></button>` : ''
}

const CARD = { width: 112, height: 148, slot: 144 }

function positions() {
  const levels = new Map(visiblePeople().map((person) => [person.id, levelOf(person.id)]))
  const visibleIds = new Set(levels.keys())
  const maxDepth = Math.max(...levels.values(), 0)
  const minLevel = Math.min(...levels.values(), 0)
  const root = rootPerson()
  const raw = new Map()
  const parentsOf = (id) => {
    const family = state.families.find((item) => item.hijos.includes(id))
    return family ? family.padres.filter((parentId) => visibleIds.has(parentId) && !raw.has(parentId)) : []
  }
  // Each person sits centred above their children. Siblings go beside them: on the outer side of a couple
  // (so the partner line stays clear) and centred under the parents for the main person.
  const place = (id, left, depth, mode) => {
    const siblings = siblingsOf(id).filter((siblingId) => visibleIds.has(siblingId) && !raw.has(siblingId))
    const before = new Set(raw.keys())
    const parents = depth >= 2 && !state.expanded.has(id) ? [] : parentsOf(id)
    let parentsWidth = 0
    parents.forEach((parentId, index) => { parentsWidth += place(parentId, left + parentsWidth, depth + 1, parents.length > 1 && index === 0 ? 'left' : 'right') })
    const count = siblings.length
    if (mode === 'center') {
      const family = state.families.find((item) => item.hijos.includes(id))
      const group = (family ? family.hijos : [id]).filter((memberId) => memberId === id || siblings.includes(memberId))
      const center = parents.length ? (raw.get(parents[0]) + raw.get(parents[parents.length - 1])) / 2 : left + group.length / 2
      group.forEach((memberId, index) => raw.set(memberId, center + index - (group.length - 1) / 2))
    } else {
      const personX = parents.length ? (raw.get(parents[0]) + raw.get(parents[parents.length - 1])) / 2 : left + 0.5 + (mode === 'left' ? count : 0)
      raw.set(id, personX)
      siblings.forEach((siblingId, index) => raw.set(siblingId, mode === 'left' ? personX - (count - index) : personX + index + 1))
    }
    const placed = [...raw.keys()].filter((key) => !before.has(key))
    const edges = placed.map((key) => raw.get(key))
    const shift = Math.max(0, left - (Math.min(...edges) - 0.5))
    placed.forEach((key) => raw.set(key, raw.get(key) + shift))
    return Math.max(...edges) + 0.5 + shift - left
  }
  if (root) place(root.id, 0, 0, 'center')
  for (let level = maxDepth - 1; level >= minLevel; level--) {
    const row = state.people.filter((person) => levels.get(person.id) === level && !raw.has(person.id))
    const parentX = (id) => { const xs = familyParents(id).map((parentId) => raw.get(parentId)).filter((x) => x !== undefined); return xs.length ? (Math.min(...xs) + Math.max(...xs)) / 2 : 0 }
    const taken = [...raw].filter(([id]) => levels.get(id) === level).map(([, x]) => x)
    row.sort((a, b) => parentX(a.id) - parentX(b.id)).forEach((person) => {
      let x = parentX(person.id)
      while (taken.some((other) => Math.abs(other - x) < 1)) x += 1
      taken.push(x)
      raw.set(person.id, x)
    })
  }
  const minX = Math.min(...raw.values(), 0)
  const margin = 50
  const positionsMap = new Map()
  raw.forEach((x, id) => positionsMap.set(id, { x: margin + CARD.width / 2 + (x - minX) * CARD.slot, y: layout.rows + (maxDepth - levels.get(id)) * layout.generationGap }))
  const width = Math.max(...[...positionsMap.values()].map((position) => position.x), 0) + CARD.width / 2 + margin
  return { positionsMap, maxDepth, minLevel, width }
}

function connections(positionsMap) {
  const paths = []
  state.families.forEach(({ padres = [], hijos = [] }, familyIndex) => {
    const parents = padres.map((id) => positionsMap.get(id)).filter(Boolean).sort((first, second) => first.x - second.x)
    const children = hijos.map((id) => positionsMap.get(id)).filter(Boolean)
    if (children.length > 1 && !parents.length) {
      const bracketY = children[0].y - 14
      const xs = children.map((child) => child.x)
      paths.push(`<path class="sibling-bracket" d="M ${Math.min(...xs)} ${bracketY} H ${Math.max(...xs)}"/>`)
      children.forEach((child) => paths.push(`<path class="sibling-bracket" d="M ${child.x} ${bracketY} V ${child.y}"/>`))
    }
    if (!parents.length || !children.length) return
    const rowY = parents[0].y
    const parentBottom = rowY + CARD.height
    const childTop = children[0].y
    const bus = childTop - (childTop - parentBottom) / 2
    const trunkX = (parents[0].x + parents[parents.length - 1].x) / 2
    const cls = `family-connection family-${familyIndex % 4}`
    if (parents.length > 1) {
      const midY = rowY + CARD.height / 2
      const from = parents[0].x + CARD.width / 2
      const to = parents[parents.length - 1].x - CARD.width / 2
      paths.push(`<path class="${cls}" d="M ${from} ${midY} H ${to}"/>`)
      paths.push(`<path class="${cls}" d="M ${trunkX} ${midY} V ${bus}"/>`)
    } else {
      paths.push(`<path class="${cls}" d="M ${trunkX} ${parentBottom} V ${bus}"/>`)
    }
    const xs = [...children.map((child) => child.x), trunkX]
    if (Math.min(...xs) !== Math.max(...xs)) paths.push(`<path class="${cls}" d="M ${Math.min(...xs)} ${bus} H ${Math.max(...xs)}"/>`)
    children.forEach((child) => paths.push(`<path class="${cls}" d="M ${child.x} ${bus} V ${child.y}"/>`))
  })
  return paths.join('')
}

function render() {
  const { positionsMap, maxDepth, minLevel, width: canvasWidth } = positions()
  const canvasHeight = layout.rows + (maxDepth - minLevel) * layout.generationGap + CARD.height + 40
  $('#treeCanvas').style.width = `${canvasWidth}px`
  $('#treeCanvas').style.height = `${canvasHeight}px`
  $('#connections').setAttribute('viewBox', `0 0 ${canvasWidth} ${canvasHeight}`)
  $('#connections').innerHTML = connections(positionsMap)
  const displayedPeople = visiblePeople()
  $('#nodes').innerHTML = displayedPeople.map((person) => {
    const position = positionsMap.get(person.id)
    const hiddenParents = familyParents(person.id).some((parentId) => !displayedPeople.some((candidate) => candidate.id === parentId))
    const siblingCount = siblingsOf(person.id).length
    const toggleable = siblingCount > 0 && person.id !== rootPerson()?.id && ancestorDistance(person.id) !== null
    const siblingsOpen = state.siblingsOpen.has(person.id)
    const certificate = certificateStatus(person)
    const hiddenChildren = familyChildren(person.id).filter((childId) => !displayedPeople.some((candidate) => candidate.id === childId)).length
    const childrenOpen = state.childrenOpen.has(person.id)
    const showChildren = (hiddenChildren > 0 || (childrenOpen && familyChildren(person.id).length)) && descendantDistance(person.id) === null && person.id !== rootPerson()?.id
    const sideDir = person.genero === 'F' ? 1 : -1
    const sibDir = siblingsOpen ? -sideDir : sideDir
    const handle = (pos, attrs, label, path, count, open) => `<button class="act pos-${pos} ${open ? 'is-open' : ''}" ${attrs} title="${label}" aria-label="${label} · ${fullName(person)}">${actionIcon(path)}${count ? `<i>${count}</i>` : ''}</button>`
    const actions = []
    const isLineage = person.id === rootPerson()?.id || ancestorDistance(person.id) !== null
    if (!isLineage) {}
    else if (hiddenParents) actions.push(handle('top', `data-expand-id="${person.id}"`, 'Mostrar padres', ACTION_ICONS.up))
    if (showChildren) actions.push(handle('bottom', `data-children-id="${person.id}"`, `${childrenOpen ? 'Ocultar' : 'Mostrar'} hijos`, childrenOpen ? ACTION_ICONS.up : ACTION_ICONS.down, childrenOpen ? 0 : hiddenChildren, childrenOpen))
    if (toggleable) actions.push(handle(sideDir < 0 ? 'left' : 'right', `data-siblings-id="${person.id}"`, `${siblingsOpen ? 'Ocultar' : 'Mostrar'} ${siblingCount} hermano/a(s)`, sibDir < 0 ? ACTION_ICONS.left : ACTION_ICONS.right, siblingsOpen ? 0 : siblingCount, siblingsOpen))
    actions.push(`<button class="act act-plus pos-corner" data-menu-id="${person.id}" title="Añadir familiar" aria-label="Añadir familiar a ${fullName(person)}" aria-haspopup="menu">${actionIcon(ACTION_ICONS.plus)}</button>`)
    const actionBar = `<div class="card-actions g-${(person.genero || 'O').toLowerCase()}" style="left:${position.x - CARD.width / 2}px;top:${position.y}px">${actions.join('')}</div>`
    const years = lifeYears(person)
    return `<button class="person-card g-${(person.genero || 'O').toLowerCase()} ${person.fallecimiento ? 'is-deceased' : ''} ${person.id === state.selectedId ? 'is-selected' : ''}" data-id="${person.id}" style="left:${position.x - CARD.width / 2}px;top:${position.y}px"><span class="card-role">${roleForPerson(person)}</span><span class="card-portrait">${avatar(person)}<span class="cert-dot ${certificate.className}" title="${certificate.label}" aria-label="${certificate.label}"></span></span><span class="card-name"><b>${person.nombre}</b><span>${person.apellidos || ''}</span></span>${years ? `<span class="card-years">${years}</span>` : ''}</button>${actionBar}`
  }).join('')
  document.querySelectorAll('.act[data-expand-id], .act[data-collapse-id]').forEach((button) => {
    const activate = (event) => {
      event.preventDefault()
      event.stopPropagation()
      const id = button.dataset.expandId || button.dataset.collapseId
      if (button.dataset.collapseId) collapseAncestors(id)
      else if (!state.expanded.has(id)) expandAncestors(id)
    }
    button.addEventListener('pointerdown', activate, { passive: false })
    button.addEventListener('click', activate)
  })
  $('#peopleCount').textContent = displayedPeople.length
  $('#generationCount').textContent = maxDepth + 1
  $('#treeCount').textContent = `${displayedPeople.length} visibles · ${state.people.length} total`
  $('#zoomLabel').textContent = `${Math.round(state.scale * 100)}%`
  applyTransform()
  renderDetails()
}

function toggleSiblings(id) {
  if (state.siblingsOpen.has(id)) state.siblingsOpen.delete(id)
  else state.siblingsOpen.add(id)
  render()
  fitView()
}
function expandAncestors(id) {
  const firstParentId = familyParents(id)[0]
  state.expanded.add(id)
  render()
  fitView()
}
function collapseAncestors(id) {
  state.expanded.delete(id)
  render()
  fitView()
}

function marriageOf(id) {
  const family = state.families.find((item) => item.padres.includes(id))
  if (!family) return null
  return { family, spouse: getPerson(family.padres.find((parentId) => parentId !== id)) }
}

function renderDetails() {
  const person = getPerson(state.selectedId)
  if (!person) { $('#detailPanel').classList.remove('open'); return }
  const parents = familyParents(person.id).map(relationLink).join('')
  const children = familyChildren(person.id).map(relationLink).join('')
  const siblings = siblingsOf(person.id).map(relationLink).join('')
  const addParentButton = familyParents(person.id).length < 2 ? `<button class="add-parent-button" id="addParent">${icon('plus')} Añadir padre o madre</button>` : ''
  const union = marriageOf(person.id)
  const marriageDetails = union && (union.family.matrimonio || union.family.lugarMatrimonio || union.spouse) ? `<div class="marriage-details"><div><strong>Matrimonio</strong><span>${union.family.matrimonio ? fullDate(union.family.matrimonio) : 'Fecha desconocida'}</span></div>${union.spouse ? `<div><strong>Con</strong><span>${fullName(union.spouse)}</span></div>` : ''}${union.family.lugarMatrimonio ? `<div><strong>Lugar</strong><span>${escapeHtml(union.family.lugarMatrimonio)}</span></div>` : ''}</div>` : ''
  const deathStatus = person.fallecimiento ? 'Fallecido' : 'En vida'
  const dateDetails = `<div class="date-details"><div><strong>Nacimiento</strong><span>${fullDate(person.nacimiento)}</span></div><div><strong>Fallecimiento</strong><span>${person.fallecimiento ? fullDate(person.fallecimiento) : 'Actualmente en vida'}</span></div></div>`
  $('#detailPanel').innerHTML = `<button class="close-panel" id="closePanel" title="Cerrar">${icon('close')}</button><div class="detail-hero">${avatar(person)}<span class="detail-tag ${person.fallecimiento ? 'is-deceased' : ''}">${deathStatus}</span></div><p class="eyebrow">FICHA PERSONAL</p><h2>${fullName(person)}</h2><p class="detail-age">${ageLabel(person)}</p>${dateDetails}${marriageDetails}<p class="birthplace"><span class="birthplace-icon">⌖</span><span><strong>Lugar de nacimiento</strong><b>${person.lugarNacimiento || 'No indicado'}</b></span></p>${person.notas ? `<p class="bio">“${person.notas}”</p>` : ''}<div class="relations"><div><span class="relation-title">PADRES</span>${parents || '<span class="empty-relation">No registrados</span>'}${addParentButton}</div><div><span class="relation-title">HERMANOS</span>${siblings || '<span class="empty-relation">No registrados</span>'}<button class="add-parent-button" id="addSibling">${icon('plus')} Añadir hermano/a</button></div><div><span class="relation-title">HIJOS</span>${children || '<span class="empty-relation">No registrados</span>'}<button class="add-parent-button" id="addChild">${icon('plus')} Añadir hijo/a</button></div></div>${documentsSection(person)}<div class="detail-actions"><button class="edit-person-button" id="editPerson">Editar datos</button></div>`
  $('#detailPanel').classList.add('open')
  $('#closePanel').addEventListener('click', closeDetails)
  $('#editPerson').addEventListener('click', () => openEditForm(person))
  $('#addSibling').addEventListener('click', () => openSiblingForm(person))
  $('#addChild').addEventListener('click', () => openChildForm(person))
  if ($('#addParent')) $('#addParent').addEventListener('click', () => openParentForm(person))
  $('#docFile').addEventListener('change', (event) => uploadDocument(person, event.target))
  document.querySelectorAll('.doc-delete').forEach((button) => button.addEventListener('click', () => deleteDocument(person, button.dataset.docId)))
}

const DOC_TYPES = { nacimiento: 'Nacimiento', bautismo: 'Bautismo', matrimonio: 'Matrimonio', defuncion: 'Defunción', militar: 'Militar', censo: 'Padrón / censo', otro: 'Otro' }
const escapeHtml = (text) => String(text).replace(/[&<>"']/g, (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
function formatSize(bytes) { return bytes > 1048576 ? `${(bytes / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB` }
function documentsSection(person) {
  const docs = (person.documentos || []).map((doc) => `<div class="doc-item"><span class="doc-type">${DOC_TYPES[doc.tipo] || 'Otro'}</span><a href="${store.documentUrl(doc)}" data-archivo="${escapeHtml(doc.archivo)}" target="_blank" rel="noopener" title="${escapeHtml(doc.nombre)}">${escapeHtml(doc.nombre)}</a><small>${formatSize(doc.tamano || 0)}</small><button class="doc-delete" data-doc-id="${doc.id}" title="Eliminar documento">${icon('close')}</button></div>`).join('')
  const options = Object.entries(DOC_TYPES).map(([value, label]) => `<option value="${value}">${label}</option>`).join('')
  return `<div class="documents"><span class="relation-title">DOCUMENTOS</span>${docs || '<span class="empty-relation">Sin documentos</span>'}<div class="doc-upload"><select id="docType">${options}</select><label class="doc-upload-button">${icon('plus')} Subir<input type="file" id="docFile" accept=".pdf,.jpg,.jpeg,.png,.webp,.gif,.tif,.tiff,.txt" hidden></label></div><p class="form-error" id="docError"></p></div>`
}
async function sendDocumentRequest(action) {
  await action()
  await loadFamily()
}
async function uploadDocument(person, input) {
  const file = input.files[0]
  if (!file) return
  try {
    if (file.size > 25 * 1024 * 1024) throw new Error('El archivo supera los 25 MB')
    await sendDocumentRequest(() => store.addDocument(person.id, $('#docType').value, file))
  } catch (error) {
    $('#docError').textContent = error.message
  }
}
async function deleteDocument(person, docId) {
  if (!confirm('¿Eliminar este documento? Se borrará también el archivo.')) return
  try {
    await sendDocumentRequest(() => store.removeDocument(person.id, docId))
  } catch (error) {
    $('#docError').textContent = error.message
  }
}

function applyTransform() {
  $('#treeCanvas').style.transform = `translate(${state.pan.x}px, ${state.pan.y}px) scale(${state.scale})`
}
function centerOnMainPerson() {
  const person = state.people.find((candidate) => candidate.rol === 'yo') || state.people[0]
  const position = person && positions().positionsMap.get(person.id)
  if (!position) return
  const viewport = $('#viewport')
  state.pan = { x: viewport.clientWidth / 2 - position.x * state.scale, y: viewport.clientHeight - 110 - position.y * state.scale }
  applyTransform()
}
// Mientras el usuario no mueva ni haga zoom, el árbol se reencuadra al cambiar el tamaño de la ventana.
let autoFit = true
new ResizeObserver(() => { if (autoFit && state.people.length) fitView() }).observe($('#viewport'))
function fitView() {
  autoFit = true
  const viewport = $('#viewport')
  const cards = [...document.querySelectorAll('#nodes .person-card')]
  const narrow = viewport.clientWidth < 720
  // Se encuadra el contenido real (no todo el lienzo), dejando hueco arriba para el título flotante.
  const box = cards.length
    ? { x1: Math.min(...cards.map((c) => c.offsetLeft)), y1: Math.min(...cards.map((c) => c.offsetTop)) - 44, x2: Math.max(...cards.map((c) => c.offsetLeft + c.offsetWidth)), y2: Math.max(...cards.map((c) => c.offsetTop + c.offsetHeight)) }
    : { x1: 0, y1: 0, x2: $('#treeCanvas').offsetWidth, y2: $('#treeCanvas').offsetHeight }
  const top = narrow ? 60 : 84
  const padding = 40
  const availW = viewport.clientWidth - padding * 2
  const availH = viewport.clientHeight - top - padding
  const fit = Math.min(1.15, availW / (box.x2 - box.x1), availH / (box.y2 - box.y1))
  state.scale = Math.max(narrow ? 0.65 : 0.2, fit)
  state.pan = { x: (viewport.clientWidth - (box.x2 - box.x1) * state.scale) / 2 - box.x1 * state.scale, y: top + (availH - (box.y2 - box.y1) * state.scale) / 2 - box.y1 * state.scale }
  $('#zoomLabel').textContent = `${Math.round(state.scale * 100)}%`
  applyTransform()
  if (narrow && state.scale > fit) centerOnMainPerson()
}
function focusPerson(id, targetY = 180) {
  const position = positions().positionsMap.get(id)
  if (!position) return
  const viewport = $('#viewport')
  state.pan = { x: viewport.clientWidth / 2 - position.x * state.scale, y: targetY - position.y * state.scale }
  applyTransform()
}
function closeDetails() { state.selectedId = null; $('#detailPanel').classList.remove('open'); render() }
function selectPerson(id) { state.selectedId = id; render() }
function setZoom(next, focal = { x: $('#viewport').clientWidth / 2, y: 280 }) {
  const previous = state.scale
  state.scale = Math.min(1.3, Math.max(0.2, next))
  state.pan.x = focal.x - ((focal.x - state.pan.x) / previous) * state.scale
  state.pan.y = focal.y - ((focal.y - state.pan.y) / previous) * state.scale
  render()
}

async function loadFamily() {
  try {
    const data = await store.load()
    if (!Array.isArray(data.personas) || !Array.isArray(data.familias)) throw new Error('El JSON debe contener personas y familias')
    const signature = JSON.stringify(data)
    if (signature !== state.lastSignature) {
      state.people = data.personas
      state.families = data.familias
      state.lastSignature = signature
      if (!getPerson(state.selectedId)) state.selectedId = null
      render()
      $('#emptyState').hidden = state.people.length > 0
      if (!state.pan.x && !state.pan.y) fitView()
    }
    $('#loadError').textContent = ''
  } catch (error) {
    $('#loadError').textContent = error.message
    console.error(error)
  }
}

function openParentForm(child) {
  $('#marriageFields').hidden = true
  $('#parentForm').reset()
  $('#parentForm').dataset.mode = 'add'
  $('#parentForm').dataset.childId = child.id
  delete $('#parentForm').dataset.personId
  $('#parentFormTitle').textContent = `Añadir padre o madre de ${child.nombre}`
  $('#parentFormHelp').textContent = 'Elige qué progenitor quieres registrar. Se añadirá directamente al árbol y quedará guardado en el JSON.'
  $('#parentSubmit').textContent = 'Guardar familiar'
  $('#parentFormError').textContent = ''
  $('#parentModal').classList.add('open')
  $('#parentModal').setAttribute('aria-hidden', 'false')
  $('#parentForm').querySelector('input').focus()
}
function openRootForm() {
  const form = $('#parentForm')
  $('#marriageFields').hidden = true
  form.reset()
  form.dataset.mode = 'root'
  delete form.dataset.childId
  delete form.dataset.personId
  $('#parentFormTitle').textContent = 'Primera persona del árbol'
  $('#parentFormHelp').textContent = 'Empieza por ti (o por quien sea el centro del árbol). Después podrás añadir padres y hermanos desde su tarjeta.'
  $('#parentSubmit').textContent = 'Crear'
  $('#parentFormError').textContent = ''
  $('#parentModal').classList.add('open')
  $('#parentModal').setAttribute('aria-hidden', 'false')
  form.elements.nombre.focus()
}
function openSiblingForm(person) {
  const form = $('#parentForm')
  $('#marriageFields').hidden = true
  form.reset()
  form.dataset.mode = 'sibling'
  form.dataset.siblingId = person.id
  delete form.dataset.childId
  delete form.dataset.personId
  form.elements.apellidos.value = person.apellidos || ''
  $('#parentFormTitle').textContent = `Añadir hermano/a de ${person.nombre}`
  $('#parentFormHelp').textContent = 'Se colocará junto a esta persona, compartiendo sus mismos padres, y quedará guardado en el JSON.'
  $('#parentSubmit').textContent = 'Guardar hermano/a'
  $('#parentFormError').textContent = ''
  $('#parentModal').classList.add('open')
  $('#parentModal').setAttribute('aria-hidden', 'false')
  form.elements.nombre.focus()
}
function openChildForm(parent) {
  const form = $('#parentForm')
  $('#marriageFields').hidden = true
  form.reset()
  form.dataset.mode = 'child'
  form.dataset.parentId = parent.id
  delete form.dataset.childId
  delete form.dataset.personId
  if (parent.genero !== 'F') form.elements.apellidos.value = parent.apellidos?.split(' ')[0] || ''
  $('#parentFormTitle').textContent = `Añadir hijo/a de ${parent.nombre}`
  $('#parentFormHelp').textContent = 'Se añadirá como hijo/a de esta persona (en su matrimonio, si lo hay) y quedará guardado.'
  $('#parentSubmit').textContent = 'Guardar hijo/a'
  $('#parentFormError').textContent = ''
  $('#parentModal').classList.add('open')
  $('#parentModal').setAttribute('aria-hidden', 'false')
  form.elements.nombre.focus()
}
function openEditForm(person) {
  const form = $('#parentForm')
  form.reset()
  form.dataset.mode = 'edit'
  form.dataset.personId = person.id
  delete form.dataset.childId
  $('#parentFormTitle').textContent = `Editar datos de ${person.nombre}`
  $('#parentFormHelp').textContent = 'Actualiza los datos de esta persona. Los cambios se guardarán en el JSON.'
  $('#parentSubmit').textContent = 'Guardar cambios'
  for (const field of ['nombre', 'apellidos', 'genero', 'nacimiento', 'fallecimiento', 'lugarNacimiento', 'certificadoNacimiento', 'notas']) {
    const input = form.elements[field]
    if (input) input.value = person[field] || ''
  }
  const union = marriageOf(person.id)
  $('#marriageFields').hidden = !union
  if (union) {
    $('#marriageTitle').textContent = `Matrimonio con ${union.spouse ? fullName(union.spouse) : 'pareja no registrada'}`
    form.elements.matrimonio.value = union.family.matrimonio || ''
    form.elements.lugarMatrimonio.value = union.family.lugarMatrimonio || ''
  }
  $('#parentFormError').textContent = ''
  $('#parentModal').classList.add('open')
  $('#parentModal').setAttribute('aria-hidden', 'false')
  form.elements.nombre.focus()
}
function closeParentForm() { $('#parentModal').classList.remove('open'); $('#parentModal').setAttribute('aria-hidden', 'true') }
async function saveParent(event) {
  event.preventDefault()
  const form = event.currentTarget
  const data = Object.fromEntries(new FormData(form))
  try {
    const isEdit = form.dataset.mode === 'edit'
    const isSibling = form.dataset.mode === 'sibling'
    const isRoot = form.dataset.mode === 'root'
    const isChild = form.dataset.mode === 'child'
    if (isChild) state.childrenOpen.add(form.dataset.parentId)
    const payload = isRoot
      ? { root: { ...data, fallecimiento: data.fallecimiento || null } }
      : isEdit
      ? { personId: form.dataset.personId, person: data }
      : isChild
        ? { parentId: form.dataset.parentId, person: { ...data, fallecimiento: data.fallecimiento || null, rol: data.genero === 'F' ? 'hija' : 'hijo' } }
      : isSibling
        ? { siblingId: form.dataset.siblingId, person: { ...data, fallecimiento: data.fallecimiento || null, rol: data.genero === 'F' ? 'hermana' : 'hermano' } }
        : { childId: form.dataset.childId, parent: { ...data, fallecimiento: data.fallecimiento || null, rol: data.genero === 'F' ? 'madre' : 'padre' } }
    await store.saveTree(isEdit ? 'PUT' : 'POST', payload)
    if (isSibling) {
      const group = [form.dataset.siblingId, ...siblingsOf(form.dataset.siblingId)]
      group.forEach((id) => state.siblingsOpen.add(id))
    }
    closeParentForm()
    await loadFamily()
    selectPerson(isRoot ? '1' : isEdit ? form.dataset.personId : isSibling ? form.dataset.siblingId : form.dataset.childId)
  } catch (error) {
    $('#parentFormError').textContent = error.message
  }
}

$('#nodes').addEventListener('click', (event) => {
  if (suppressClick) { event.preventDefault(); event.stopPropagation(); return }
  const kids = event.target.closest('[data-children-id]')
  if (kids) { event.stopPropagation(); const id = kids.dataset.childrenId; if (state.childrenOpen.has(id)) state.childrenOpen.delete(id); else state.childrenOpen.add(id); render(); return }
  const toggle = event.target.closest('[data-siblings-id]')
  if (toggle) { event.stopPropagation(); toggleSiblings(toggle.dataset.siblingsId); return }
  const plus = event.target.closest('.act-plus')
  if (plus) { event.stopPropagation(); const box = plus.getBoundingClientRect(); openMenu(plus.dataset.menuId, box.left - 150, box.bottom + 6); return }
  const card = event.target.closest('.person-card')
  if (card) selectPerson(card.dataset.id)
})
$('#detailPanel').addEventListener('click', (event) => {
  const docLink = event.target.closest('.doc-item a')
  if (docLink && store.mode === 'local') {
    event.preventDefault()
    const doc = getPerson(state.selectedId)?.documentos?.find((d) => d.archivo === docLink.dataset.archivo)
    if (doc) store.openDocument(doc).catch((error) => { $('#docError').textContent = error.message })
    return
  } const link = event.target.closest('.relation-link'); if (link) selectPerson(link.dataset.id) })
$('#parentForm').addEventListener('submit', saveParent)
$('#closeParentModal').addEventListener('click', closeParentForm)
$('#cancelParent').addEventListener('click', closeParentForm)
$('#parentModal').addEventListener('click', (event) => { if (event.target.id === 'parentModal') closeParentForm() })
$('#zoomIn').addEventListener('click', () => setZoom(state.scale + 0.1))
$('#zoomOut').addEventListener('click', () => setZoom(state.scale - 0.1))
$('#resetView').addEventListener('click', fitView)
$('#expandAll').addEventListener('click', () => {
  state.people.forEach((person) => { state.expanded.add(person.id); state.siblingsOpen.add(person.id); state.childrenOpen.add(person.id) })
  render()
  fitView()
})
$('#collapseAll').addEventListener('click', () => {
  state.expanded.clear()
  state.siblingsOpen.clear()
  state.childrenOpen.clear()
  render()
  fitView()
})
const touchPointers = new Map()
let pinchDistance = 0
const distanceBetween = (first, second) => Math.hypot(second.x - first.x, second.y - first.y)
const centerBetween = (first, second) => ({ x: (first.x + second.x) / 2, y: (first.y + second.y) / 2 })
$('#viewport').addEventListener('wheel', (event) => {
  autoFit = false
  if (event.ctrlKey) {
    event.preventDefault()
    setZoom(state.scale + (event.deltaY < 0 ? 0.08 : -0.08), { x: event.offsetX, y: event.offsetY })
    return
  }
  event.preventDefault()
  state.pan.x -= event.deltaX
  state.pan.y -= event.deltaY
  applyTransform()
}, { passive: false })
$('#viewport').addEventListener('pointerdown', (event) => {
  autoFit = false
  if (event.target.closest('.person-card, .card-actions, .canvas-controls, .canvas-legend')) return
  if (event.pointerType === 'touch') {
    event.preventDefault()
    touchPointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
    $('#viewport').setPointerCapture(event.pointerId)
    if (touchPointers.size === 2) {
      const [first, second] = touchPointers.values()
      pinchDistance = distanceBetween(first, second)
    } else {
      state.dragStart = { x: event.clientX, y: event.clientY }
    }
  } else {
    state.dragging = true
    state.dragStart = { x: event.clientX - state.pan.x, y: event.clientY - state.pan.y }
    $('#viewport').setPointerCapture(event.pointerId)
  }
  $('#viewport').classList.add('is-dragging')
}, { passive: false })
$('#viewport').addEventListener('pointermove', (event) => {
  if (event.pointerType === 'touch' && touchPointers.has(event.pointerId)) {
    event.preventDefault()
    touchPointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
    if (touchPointers.size === 1) {
      const point = touchPointers.get(event.pointerId)
      state.pan.x += point.x - state.dragStart.x
      state.pan.y += point.y - state.dragStart.y
      state.dragStart = point
      applyTransform()
    } else {
      const [first, second] = touchPointers.values()
      const distance = distanceBetween(first, second)
      const focalPoint = centerBetween(first, second)
      const rect = $('#viewport').getBoundingClientRect()
      const focal = { x: focalPoint.x - rect.left, y: focalPoint.y - rect.top }
      const previousScale = state.scale
      const nextScale = Math.min(1.3, Math.max(0.2, previousScale * distance / (pinchDistance || distance)))
      const worldX = (focal.x - state.pan.x) / previousScale
      const worldY = (focal.y - state.pan.y) / previousScale
      state.scale = nextScale
      state.pan.x = focal.x - worldX * nextScale
      state.pan.y = focal.y - worldY * nextScale
      pinchDistance = distance
      applyTransform()
    }
    return
  }
  if (state.dragging) {
    state.pan = { x: event.clientX - state.dragStart.x, y: event.clientY - state.dragStart.y }
    applyTransform()
  }
})
;['pointerup', 'pointercancel'].forEach((name) => $('#viewport').addEventListener(name, (event) => {
  if (event.pointerType === 'touch') touchPointers.delete(event.pointerId)
  if (touchPointers.size < 2) pinchDistance = 0
  if (touchPointers.size === 1) {
    const [point] = touchPointers.values()
    state.dragStart = point
  }
  if (!touchPointers.size) state.dragging = false
  $('#viewport').classList.remove('is-dragging')
}))

const normalize = (text) => String(text ?? '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
function revealPerson(id) {
  const root = rootPerson()
  const parentOf = new Map()
  const queue = root ? [root.id] : []
  const seen = new Set(queue)
  while (queue.length) {
    const current = queue.shift()
    for (const parentId of familyParents(current)) {
      if (seen.has(parentId)) continue
      seen.add(parentId)
      parentOf.set(parentId, current)
      queue.push(parentId)
    }
  }
  const open = (target) => { for (let node = parentOf.get(target); node; node = parentOf.get(node)) state.expanded.add(node) }
  if (seen.has(id)) open(id)
  else {
    const anchor = siblingsOf(id).find((siblingId) => seen.has(siblingId))
    if (anchor) { open(anchor); state.siblingsOpen.add(anchor) }
    else {
      const via = new Map([[id, null]])
      const up = [id]
      while (up.length) {
        const current = up.shift()
        if (seen.has(current)) {
          open(current)
          for (let node = current; node && node !== id; node = via.get(node)) state.childrenOpen.add(node)
          break
        }
        familyParents(current).forEach((parentId) => { if (!via.has(parentId)) { via.set(parentId, current); up.push(parentId) } })
      }
    }
  }
}
function openSearch() {
  $('#searchPanel').hidden = false
  $('#searchInput').value = ''
  renderSearch()
  $('#searchInput').focus()
}
function closeSearch() { $('#searchPanel').hidden = true }
function renderSearch() {
  const terms = normalize($('#searchInput').value).split(/\s+/).filter(Boolean)
  const found = state.people
    .filter((person) => { const haystack = normalize(`${fullName(person)} ${person.lugarNacimiento || ''}`); return terms.every((term) => haystack.includes(term)) })
    .slice(0, 30)
  $('#searchResults').innerHTML = found.length
    ? found.map((person) => `<li><button type="button" data-id="${person.id}">${avatar(person)}<span><b>${escapeHtml(fullName(person))}</b><small>${escapeHtml([person.rol, ageLabel(person), person.lugarNacimiento].filter(Boolean).join(' · '))}</small></span></button></li>`).join('')
    : '<li class="search-empty">Sin resultados</li>'
}
function goToPerson(id) {
  closeSearch()
  revealPerson(id)
  state.selectedId = id
  render()
  focusPerson(id, Math.round($('#viewport').clientHeight / 2 - 40))
}
$('#searchButton').addEventListener('click', () => ($('#searchPanel').hidden ? openSearch() : closeSearch()))
$('#searchInput').addEventListener('input', renderSearch)
$('#searchInput').addEventListener('keydown', (event) => {
  if (event.key === 'Escape') closeSearch()
  if (event.key === 'Enter') { const first = $('#searchResults button'); if (first) goToPerson(first.dataset.id) }
})
$('#searchResults').addEventListener('click', (event) => { const button = event.target.closest('button'); if (button) goToPerson(button.dataset.id) })
document.addEventListener('pointerdown', (event) => {
  if (!$('#searchPanel').hidden && !event.target.closest('#searchPanel, #searchButton')) closeSearch()
  if (!$('#personMenu').hidden && !event.target.closest('#personMenu')) closeMenu()
})
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape') closeMenu()
  const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(event.target.tagName)
  if (!typing && (event.key === '/' || ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k'))) { event.preventDefault(); openSearch() }
})

let menuPersonId = null
let suppressClick = false
function closeMenu() { $('#personMenu').hidden = true; menuPersonId = null }
function openMenu(personId, x, y) {
  menuPersonId = personId
  const menu = $('#personMenu')
  const person = getPerson(personId)
  const inLine = ancestorDistance(personId) !== null || isAncestorSibling(personId)
  menu.innerHTML = [
    inLine && familyParents(personId).length < 2 ? '<button type="button" data-action="addParent"><b>+</b> Añadir padre o madre</button>' : '',
    '<button type="button" data-action="addSibling"><b>+</b> Añadir hermano/a</button>',
    '<button type="button" data-action="addChild"><b>+</b> Añadir hijo/a</button>',
    '<hr>',
    '<button type="button" data-action="open">Ver ficha</button>',
    '<button type="button" data-action="edit">Editar datos</button>',
    '<button type="button" data-action="delete" class="danger">Borrar persona</button>'
  ].join('')
  menu.setAttribute('aria-label', `Acciones para ${person ? fullName(person) : ''}`)
  menu.hidden = false
  menu.style.left = `${Math.max(8, Math.min(x, innerWidth - menu.offsetWidth - 8))}px`
  menu.style.top = `${Math.max(8, Math.min(y, innerHeight - menu.offsetHeight - 8))}px`
}
async function deletePerson(person) {
  if (!confirm(`¿Borrar a ${fullName(person)}? Se eliminarán también sus documentos y no se puede deshacer.`)) return
  try {
    await store.deletePerson(person.id)
    if (state.selectedId === person.id) state.selectedId = null
    state.lastSignature = ''
    await loadFamily()
  } catch (error) { alert(error.message) }
}
$('#personMenu').addEventListener('click', (event) => {
  const action = event.target.closest('button')?.dataset.action
  const person = getPerson(menuPersonId)
  closeMenu()
  if (!person || !action) return
  if (action === 'open') selectPerson(person.id)
  else if (action === 'edit') openEditForm(person)
  else if (action === 'addParent') openParentForm(person)
  else if (action === 'addSibling') openSiblingForm(person)
  else if (action === 'addChild') openChildForm(person)
  else deletePerson(person)
})
$('#nodes').addEventListener('contextmenu', (event) => {
  const card = event.target.closest('.person-card')
  if (!card) return
  event.preventDefault()
  openMenu(card.dataset.id, event.clientX, event.clientY)
})
// Pulsación larga (táctil): abre el mismo menú que el clic derecho.
let pressTimer = null
let pressStart = null
$('#nodes').addEventListener('pointerdown', (event) => {
  const card = event.target.closest('.person-card')
  if (!card || event.pointerType !== 'touch') return
  pressStart = { x: event.clientX, y: event.clientY }
  clearTimeout(pressTimer)
  pressTimer = setTimeout(() => {
    suppressClick = true
    setTimeout(() => { suppressClick = false }, 800)
    openMenu(card.dataset.id, pressStart.x, pressStart.y)
  }, 550)
})
$('#nodes').addEventListener('pointermove', (event) => {
  if (pressTimer && Math.hypot(event.clientX - pressStart.x, event.clientY - pressStart.y) > 10) { clearTimeout(pressTimer); pressTimer = null }
})
;['pointerup', 'pointercancel', 'pointerleave'].forEach((name) => $('#nodes').addEventListener(name, () => { clearTimeout(pressTimer); pressTimer = null }))

$('#emptyStart').addEventListener('click', openRootForm)
$('#demoClear').addEventListener('click', async () => {
  if (!confirm('Se borrará el árbol de ejemplo de este dispositivo. ¿Continuar?')) return
  try { await store.clear(); $('#demoBanner').hidden = true; state.lastSignature = ''; await loadFamily() } catch (error) { alert(error.message) }
})
function setDataMenu(open) {
  $('#dataMenu').hidden = !open
  $('#dataButton').setAttribute('aria-expanded', String(open))
}
$('#dataButton').addEventListener('click', (event) => { event.stopPropagation(); setDataMenu($('#dataMenu').hidden) })
document.addEventListener('click', (event) => { if (!event.target.closest('.menu-wrap')) setDataMenu(false) })
document.addEventListener('keydown', (event) => { if (event.key === 'Escape') setDataMenu(false) })
$('#exportButton').addEventListener('click', () => { setDataMenu(false); store.exportFile().catch((error) => alert(error.message)) })
$('#importInput').addEventListener('change', () => setDataMenu(false))
$('#exportImageButton').addEventListener('click', () => { setDataMenu(false); exportTreeImage().catch((error) => alert(`No se pudo generar la imagen: ${error.message}`)) })

// Exporta el árbol completo: despliega todas las ramas, clona el lienzo dentro de un SVG con estilos y fuentes incrustados y restaura la vista.
let exportFontCss = null
async function embeddedFonts() {
  if (exportFontCss !== null) return exportFontCss
  try {
    const css = await (await fetch('https://fonts.googleapis.com/css2?family=DM+Mono:wght@500&family=Manrope:wght@500;700;800&display=swap')).text()
    const faces = css.split('@font-face').slice(1).filter((face) => /unicode-range:[^;]*U\+0000-00FF/.test(face))
    exportFontCss = (await Promise.all(faces.map(async (face) => {
      const url = face.match(/url\(([^)]+)\)/)[1]
      const blob = await (await fetch(url)).blob()
      const data = await new Promise((resolve) => { const reader = new FileReader(); reader.onload = () => resolve(reader.result); reader.readAsDataURL(blob) })
      return `@font-face${face.replace(url, data)}`
    }))).join('\n')
  } catch { exportFontCss = '' }
  return exportFontCss
}
function snapshotFullTree() {
  const saved = { expanded: new Set(state.expanded), siblingsOpen: new Set(state.siblingsOpen), childrenOpen: new Set(state.childrenOpen) }
  state.people.forEach((person) => { state.expanded.add(person.id); state.siblingsOpen.add(person.id); state.childrenOpen.add(person.id) })
  render()
  const canvas = $('#treeCanvas')
  const cards = [...canvas.querySelectorAll('.person-card')]
  const box = cards.length && {
    x1: Math.min(...cards.map((c) => c.offsetLeft)), y1: Math.min(...cards.map((c) => c.offsetTop)),
    x2: Math.max(...cards.map((c) => c.offsetLeft + c.offsetWidth)), y2: Math.max(...cards.map((c) => c.offsetTop + c.offsetHeight))
  }
  const clone = canvas.cloneNode(true)
  const canvasWidth = canvas.offsetWidth
  Object.assign(state, saved)
  render()
  return { clone, box, canvasWidth, count: cards.length }
}
async function exportTreeImage() {
  const { clone, box, canvasWidth, count } = snapshotFullTree()
  if (!count) throw new Error('No hay personas que exportar')
  const margin = 56
  const header = 84
  const footer = 64
  const contentWidth = box.x2 - box.x1
  const width = Math.max(720, contentWidth + margin * 2)
  const height = header + (box.y2 - box.y1) + footer + margin
  const offsetX = (width - contentWidth) / 2 - box.x1
  const offsetY = header - box.y1
  clone.removeAttribute('id')
  clone.querySelectorAll('.card-actions').forEach((el) => el.remove())
  clone.querySelectorAll('.is-selected').forEach((el) => el.classList.remove('is-selected'))
  clone.querySelectorAll('[id]').forEach((el) => el.removeAttribute('id'))
  Object.assign(clone.style, { position: 'absolute', left: `${offsetX}px`, top: `${offsetY}px`, transform: 'none', transition: 'none', width: `${canvasWidth}px` })
  const [css, fonts] = await Promise.all([
    fetch(document.querySelector('link[rel=stylesheet][href*="styles.css"]').href).then((r) => r.text()),
    embeddedFonts()
  ])
  const legend = [['is-requested', 'Certificado solicitado'], ['is-pending', 'En proceso'], ['is-not-requested', 'No solicitado']]
    .map(([cls, label]) => `<span><i class="cert-dot ${cls}"></i>${label}</span>`).join('')
  const date = new Date().toLocaleDateString('es-ES', { day: 'numeric', month: 'long', year: 'numeric' })
  const markup = `<div xmlns="http://www.w3.org/1999/xhtml" class="export-sheet" style="width:${width}px;height:${height}px">
    <div class="export-head"><span class="export-mark">✣</span><div><h1>Árbol <em>${escapeHtml(store.treeName)}</em></h1><p>${count} personas · ${date}</p></div></div>
    ${new XMLSerializer().serializeToString(clone)}
    <div class="export-foot"><div class="export-legend">${legend}</div><span>genoma<b>.</b>tree</span></div></div>`
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><style><![CDATA[${fonts}\n${css.replace(/@import[^;]+;/g, '')}]]></style><foreignObject width="100%" height="100%">${markup}</foreignObject></svg>`
  const image = new Image()
  await new Promise((resolve, reject) => {
    image.onload = resolve
    image.onerror = () => reject(new Error('el navegador no pudo renderizar el árbol'))
    image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  })
  const scale = Math.min(3, 8000 / Math.max(width, height))
  const out = document.createElement('canvas')
  out.width = Math.round(width * scale)
  out.height = Math.round(height * scale)
  const ctx = out.getContext('2d')
  ctx.scale(scale, scale)
  ctx.drawImage(image, 0, 0)
  const blob = await new Promise((resolve) => out.toBlob(resolve, 'image/png'))
  if (!blob) throw new Error('no se pudo codificar la imagen')
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download = `${store.treeName.replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '') || 'arbol'}.png`
  document.body.append(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(link.href), 10000)
}
for (const selector of ['#importInput', '#emptyImportInput']) $(selector).addEventListener('change', async (event) => {
  const [file] = event.target.files
  event.target.value = ''
  if (!file || (state.people.length && !confirm('Esto REEMPLAZARÁ todos los datos actuales (personas, familias y documentos) por los del archivo. ¿Continuar?'))) return
  try { await store.importFile(file); state.lastSignature = ''; await loadFamily() } catch (error) { alert(error.message) }
})
GTStore.create().then(async (created) => {
  store = created
  $('#accountLink').hidden = store.mode !== 'http'
  const [, prefix = 'Árbol ', rest = store.treeName] = store.treeName.match(/^(Árbol (?:de )?)(.+)$/i) || []
  $('#treeTitle span').textContent = prefix
  $('#treeTitle em').textContent = rest
  document.title = `${store.treeName} · genoma.tree`
  if (store.trees.length > 1) {
    const select = $('#treeSelect')
    select.hidden = false
    for (const tree of store.trees) select.append(new Option(tree.nombre, tree.id, false, tree.id === store.current.id))
    select.addEventListener('change', () => { store.setTree(select.value); location.reload() })
  }
  document.querySelectorAll('#dataMenu [data-transfer]').forEach((el) => { el.hidden = !store.canTransfer })
  if (store.mode === 'local' && (await store.isDemo())) $('#demoBanner').hidden = false
  loadFamily()
  if (store.polls) setInterval(loadFamily, 2000)
})

let printBackup = null
window.addEventListener('beforeprint', () => {
  const canvas = $('#treeCanvas')
  const width = canvas.offsetWidth
  const height = canvas.offsetHeight
  const scale = Math.min(1, 1040 / width, 700 / height)
  printBackup = { height: $('#viewport').style.height }
  canvas.style.transition = 'none'
  canvas.style.transform = `scale(${scale})`
  $('#viewport').style.height = `${height * scale}px`
  $('#viewport').style.width = `${width * scale}px`
})
window.addEventListener('afterprint', () => {
  if (!printBackup) return
  $('#viewport').style.height = printBackup.height
  $('#viewport').style.width = ''
  $('#treeCanvas').style.transition = ''
  printBackup = null
  applyTransform()
})
