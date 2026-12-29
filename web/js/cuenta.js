const $ = (s) => document.querySelector(s)
const esc = (v) => String(v ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))
let me = null

async function api(path, method = 'GET', body) {
  const response = await fetch(path, { method, headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined })
  if (response.status === 401) { location.href = './login.html'; throw new Error('Sesión caducada') }
  const data = await response.json().catch(() => ({}))
  if (!response.ok) throw new Error(data.error || 'Error inesperado')
  return data
}
const say = (el, text, ok) => { el.textContent = text; el.className = ok ? 'msg ok' : 'msg' }

async function load() {
  me = await api('/api/sesion')
  $('#who').textContent = me.usuario
  $('#roleInfo').textContent = `Rol: ${me.rol}`
  renderTFA()
  loadTrees()
  if (me.rol === 'admin') { $('#adminUsers').hidden = false; $('#adminAudit').hidden = false; loadUsers(); loadAudit() }
}

function renderTFA() {
  const box = $('#tfa')
  if (me.dobleFactor) {
    box.innerHTML = `<p class="muted">Activada. Se pedirá un código al iniciar sesión.</p><form id="offForm"><label>Contraseña<input type="password" name="contrasena" required autocomplete="current-password"></label><label>Código actual o de recuperación<input name="codigo" required autocomplete="one-time-code"></label><button class="button-secondary">Desactivar</button><p class="msg" id="tfaMsg"></p></form>`
    $('#offForm').onsubmit = async (e) => {
      e.preventDefault()
      const f = new FormData(e.target)
      try { await api('/api/cuenta/2fa/desactivar', 'POST', { contrasena: f.get('contrasena'), codigo: f.get('codigo') }); await load() } catch (err) { say($('#tfaMsg'), err.message) }
    }
    return
  }
  box.innerHTML = `<p class="muted">Añade una capa extra con una app como Aegis, Google Authenticator o 2FAS.</p><form id="onForm"><label>Contraseña<input type="password" name="contrasena" required autocomplete="current-password"></label><button class="button-primary">Activar</button><p class="msg" id="tfaMsg"></p></form>`
  $('#onForm').onsubmit = async (e) => {
    e.preventDefault()
    try {
      const d = await api('/api/cuenta/2fa/iniciar', 'POST', { contrasena: new FormData(e.target).get('contrasena') })
      box.innerHTML = `<p class="muted">Escanea el QR y escribe el código de 6 dígitos.</p><img class="qr" alt="QR 2FA" src="${esc(d.qr)}"><p class="muted">Clave manual: <code>${esc(d.secreto)}</code></p><form id="codeForm" class="inline"><input name="codigo" inputmode="numeric" placeholder="123456" required autocomplete="one-time-code"><button class="button-primary">Confirmar</button></form><p class="msg" id="tfaMsg"></p>`
      $('#codeForm').onsubmit = async (ev) => {
        ev.preventDefault()
        try {
          const r = await api('/api/cuenta/2fa/activar', 'POST', { codigo: new FormData(ev.target).get('codigo') })
          me.dobleFactor = true
          box.innerHTML = `<p class="muted"><strong>Guarda estos códigos de recuperación.</strong> Cada uno sirve una sola vez y no se volverán a mostrar.</p><div class="codes">${r.codigosRecuperacion.map((c) => `<div>${esc(c)}</div>`).join('')}</div><p><button class="button-secondary" id="done">Hecho</button></p>`
          $('#done').onclick = renderTFA
        } catch (err) { say($('#tfaMsg'), err.message) }
      }
    } catch (err) { say($('#tfaMsg'), err.message) }
  }
}

$('#pwForm').onsubmit = async (e) => {
  e.preventDefault()
  const f = new FormData(e.target)
  try {
    await api('/api/cuenta/contrasena', 'POST', { actual: f.get('actual'), nueva: f.get('nueva') })
    e.target.reset(); say($('#pwMsg'), 'Contraseña actualizada. Se cerraron tus otras sesiones.', true)
  } catch (err) { say($('#pwMsg'), err.message) }
}

async function loadTrees() {
  const trees = await api('/api/arboles')
  const blocks = await Promise.all(trees.map(async (t) => {
    let members = ''
    if (t.gestionar) {
      const list = await api(`/api/arboles/${t.id}/miembros`)
      members = `<ul class="members">${list.map((m) => `<li>${esc(m.usuario)} · ${m.propietario ? 'propietario' : m.editar ? 'edita' : 'lee'}${m.propietario ? '' : ` <button data-tree="${t.id}" data-act="quitar" data-user="${m.id}">Quitar</button>`}</li>`).join('')}</ul><form class="inline" data-share="${t.id}"><input name="usuario" placeholder="Compartir con (usuario)" required><select name="editar"><option value="0">solo lectura</option><option value="1">puede editar</option></select><button>Compartir</button></form>`
    }
    const actions = t.gestionar ? `<button data-tree="${t.id}" data-act="renombrar" data-name="${esc(t.nombre)}">Renombrar</button><button data-tree="${t.id}" data-act="borrar">Borrar</button>` : ''
    return `<div class="tree-row"><strong>${esc(t.nombre)}</strong> <span class="muted">${t.propietario ? 'tuyo' : t.editar ? 'compartido (editas)' : 'compartido (lectura)'}</span> ${actions}${members}</div>`
  }))
  $('#treeList').innerHTML = blocks.join('') || '<p class="muted">No tienes ningún árbol. Crea uno abajo.</p>'
}
const treeAction = async (el) => {
  const { tree, act } = el.dataset
  if (act === 'renombrar') { const nombre = prompt('Nuevo nombre:', el.dataset.name); if (!nombre) return; await api(`/api/arboles/${tree}`, 'PATCH', { nombre }) }
  else if (act === 'borrar') { if (!confirm('¿Borrar este árbol con todas sus personas y documentos? No se puede deshacer.')) return; await api(`/api/arboles/${tree}`, 'DELETE') }
  else if (act === 'quitar') await api(`/api/arboles/${tree}/miembros?usuarioId=${el.dataset.user}`, 'DELETE')
  say($('#treeMsg'), 'Hecho', true); await loadTrees()
}
$('#treeList').addEventListener('click', (e) => { const b = e.target.closest('button[data-act]'); if (b) treeAction(b).catch((err) => say($('#treeMsg'), err.message)) })
$('#treeList').addEventListener('submit', async (e) => {
  e.preventDefault()
  const f = new FormData(e.target)
  try { await api(`/api/arboles/${e.target.dataset.share}/miembros`, 'POST', { usuario: f.get('usuario'), editar: f.get('editar') === '1' }); say($('#treeMsg'), 'Árbol compartido', true); await loadTrees() } catch (err) { say($('#treeMsg'), err.message) }
})
$('#newTree').onsubmit = async (e) => {
  e.preventDefault()
  try { await api('/api/arboles', 'POST', { nombre: new FormData(e.target).get('nombre') }); e.target.reset(); say($('#treeMsg'), 'Árbol creado', true); await loadTrees() } catch (err) { say($('#treeMsg'), err.message) }
}

async function loadUsers() {
  const users = await api('/api/usuarios')
  $('#userRows').innerHTML = users.map((u) => `<tr><td>${esc(u.usuario)}${u.id === me.id ? ' (tú)' : ''}</td><td><select data-act="rol" data-id="${u.id}">${['lector', 'editor', 'admin'].map((r) => `<option${r === u.rol ? ' selected' : ''}>${r}</option>`).join('')}</select></td><td>${u.activo ? 'activo' : 'desactivado'}</td><td>${u.dobleFactor ? 'sí' : 'no'}</td><td><button data-act="activo" data-id="${u.id}" data-v="${!u.activo}">${u.activo ? 'Desactivar' : 'Activar'}</button><button data-act="clave" data-id="${u.id}">Nueva contraseña</button>${u.dobleFactor ? `<button data-act="reset2fa" data-id="${u.id}">Quitar 2FA</button>` : ''}<button data-act="borrar" data-id="${u.id}">Borrar</button></td></tr>`).join('')
}
const userAction = async (el) => {
  const { act, id } = el.dataset
  const url = `/api/usuarios/${id}`
  if (act === 'rol') await api(url, 'PATCH', { rol: el.value })
  else if (act === 'activo') await api(url, 'PATCH', { activo: el.dataset.v === 'true' })
  else if (act === 'clave') { const p = prompt('Nueva contraseña (mín. 10 caracteres):'); if (!p) return; await api(url, 'PATCH', { contrasena: p }) }
  else if (act === 'reset2fa') { if (!confirm('¿Quitar la verificación en dos pasos a este usuario?')) return; await api(`${url}/2fa/reset`, 'POST') }
  else if (act === 'borrar') { if (!confirm('¿Borrar este usuario?')) return; await api(url, 'DELETE') }
  say($('#userMsg'), 'Hecho', true); await loadUsers(); loadAudit()
}
$('#userRows').addEventListener('change', (e) => { if (e.target.dataset.act === 'rol') userAction(e.target).catch((err) => { say($('#userMsg'), err.message); loadUsers() }) })
$('#userRows').addEventListener('click', (e) => { const b = e.target.closest('button'); if (b) userAction(b).catch((err) => say($('#userMsg'), err.message)) })
$('#newUser').onsubmit = async (e) => {
  e.preventDefault()
  const f = new FormData(e.target)
  try { await api('/api/usuarios', 'POST', { usuario: f.get('usuario'), contrasena: f.get('contrasena'), rol: f.get('rol') }); e.target.reset(); say($('#userMsg'), 'Usuario creado', true); loadUsers(); loadAudit() } catch (err) { say($('#userMsg'), err.message) }
}
async function loadAudit() {
  const rows = await api('/api/auditoria')
  $('#auditRows').innerHTML = rows.map((r) => `<tr><td>${esc(new Date(r.fecha * 1000).toLocaleString('es-ES'))}</td><td>${esc(r.usuario)}</td><td>${esc(r.accion)}</td><td>${esc(r.detalle)}</td><td>${esc(r.ip)}</td></tr>`).join('')
}
$('#logout').onclick = async () => { await fetch('/api/logout', { method: 'POST' }); location.href = './login.html' }
load().catch((err) => { $('#who').textContent = err.message })
