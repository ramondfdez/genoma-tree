if (window.Capacitor) location.replace('./')
const form = document.querySelector('#loginForm')
const submit = document.querySelector('#loginSubmit')
const password = document.querySelector('#password')
document.querySelector('#togglePassword').addEventListener('click', (event) => {
  const show = password.type === 'password'
  password.type = show ? 'text' : 'password'
  event.target.textContent = show ? 'Ocultar' : 'Mostrar'
  event.target.setAttribute('aria-label', show ? 'Ocultar contraseña' : 'Mostrar contraseña')
})
const errorBox = document.querySelector('#loginError')

// Sin backend (p. ej. GitHub Pages) no hay API de sesión: se ofrece la demo pública.
fetch('./api/sesion').then((response) => {
  if (response.status === 200) location.href = './'
  else if (response.status !== 401) throw new Error('sin backend')
}).catch(() => {
  form.querySelectorAll('input, #loginSubmit').forEach((element) => { element.disabled = true })
  document.querySelector('.login-lead').textContent = 'Esta versión pública usa datos ficticios de ejemplo.'
  document.querySelector('#demoLink').hidden = false
})

form.addEventListener('submit', async (event) => {
  event.preventDefault()
  errorBox.textContent = ''
  submit.disabled = true
  submit.textContent = 'Entrando…'
  const data = new FormData(form)
  try {
    const response = await fetch('./api/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ usuario: data.get('usuario'), contrasena: data.get('contrasena'), codigo: data.get('codigo') || '' }) })
    const result = await response.json()
    if (result.requiere2fa) {
      document.querySelector('#codeField').hidden = false
      document.querySelector('#code').focus()
    }
    if (!response.ok) throw new Error(result.error || 'No se pudo iniciar sesión')
    location.href = './'
  } catch (error) {
    errorBox.textContent = error.message
    submit.disabled = false
    submit.textContent = 'Entrar'
  }
})
