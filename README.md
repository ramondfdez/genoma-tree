# genoma.tree

Árbol familiar interactivo construido con HTML, CSS y JavaScript vanilla. La aplicación carga la información genealógica desde `familia.json`, representa las relaciones en un lienzo navegable y permite explorar cada persona desde su tarjeta.

La versión pública usa datos ficticios y está marcada como ejemplo.

## Características

- Visualización jerárquica de antepasados y descendientes.
- Tarjetas con nombre, apellidos, fechas y rol familiar.
- Conexiones SVG entre generaciones.
- Arrastre para explorar y controles de zoom.
- Panel de detalle al seleccionar una persona.
- Documentos por persona (certificados de nacimiento, bautismo, matrimonio, defunción, militares, padrones…): desde la ficha, sección **Documentos**, se suben PDF o imágenes (máx. 25 MB). Se guardan en `data/documentos/<id>/` (ignorado por Git) y se referencian en la base de datos.
- Alta de hermanos (y por tanto tíos o tíos abuelos) con el botón + del borde de cada tarjeta o desde la ficha.
- Exportación del árbol a PNG.
- Recarga automática de `familia.json` durante el desarrollo.
- Publicación automática en GitHub Pages.

## Servidor self-hosted

El backend es un único binario en Go con SQLite ([`backend/`](backend)). Gestiona sesiones, usuarios con roles (`admin`, `editor`, `lector`; los lectores no pueden modificar nada), el árbol y los documentos. Todo vive en un directorio de datos (`genoma.db` y `documentos/`), que es lo único que hay que respaldar.

Solo `login.html` y los recursos estáticos son públicos; `familia.json`, `documentos/` y la API exigen sesión. Las sesiones duran 30 días, se guardan hasheadas en la base de datos, la cookie es `HttpOnly` + `SameSite=Strict`, y tras 5 intentos fallidos se bloquea la IP 5 minutos. Las contraseñas usan argon2id. En GitHub Pages no hay backend: `login.html` ofrece entrar con la sesión demo.

```bash
cd backend
go run . crear-usuario <nombre> --rol admin   # contraseña por prompt
go run . serve --data ../data --web ..        # http://127.0.0.1:8000
```

### Usuarios, roles y 2FA

- **Primer administrador:** no hay registro público. `./start-server` lo pide por terminal en el primer arranque; en otros casos usa `go run . primer-admin` o `crear-usuario <nombre> --rol admin` (Docker: `docker compose run --rm genoma-tree crear-usuario <nombre> --rol admin`). El resto de usuarios los crea ese admin desde **Mi cuenta**.
- Roles: `admin` (gestiona usuarios y edita), `editor` (edita) y `lector` (solo consulta).
- Cada usuario puede cambiar su contraseña y activar la verificación en dos pasos (TOTP + 10 códigos de recuperación) desde **Mi cuenta** (el botón «GT» de la cabecera).
- Los administradores crean, desactivan, cambian de rol y borran usuarios, restablecen contraseñas o 2FA y consultan el registro de auditoría en esa misma página.
- **Árboles separados por usuario:** al crear un usuario `admin` o `editor` se le crea su propio árbol vacío, que solo ve él. Desde **Mi cuenta → Mis árboles** se pueden crear más, renombrarlos, borrarlos y compartirlos con otros usuarios (solo lectura o edición). Un `admin` ve todos los árboles. Exportar/importar `.gtree` actúa sobre el árbol seleccionado y requiere ser su propietario (o admin). Si hay varios árboles, aparece un selector en la cabecera. Los documentos se guardan en `documentos/t<id>/`; las bases de datos antiguas se migran solas a un árbol «Mi familia» compartido con los usuarios existentes.
- Si un administrador pierde el acceso: `go run . cambiar-contrasena <nombre>` y `go run . reset-2fa <nombre>` (o `docker compose run --rm genoma-tree ...`).

### Copias y modo sin servidor (.gtree)

- **`.gtree`** es un zip sin cifrar con `gtree.json` y `documentos/…`. Sirve para mover datos entre el servidor y las apps locales.
- También puedes importar directamente un `familia.json` (sin documentos). Con el árbol vacío aparecen «+ Añadir primera persona» y un enlace para importar.
- Servidor: el propietario del árbol (o un admin) tiene **Exportar** e **Importar** en la cabecera (la importación *reemplaza* el árbol seleccionado y sus documentos).
- Sin servidor (p. ej. la demo de GitHub Pages o la app Android): la web detecta que no hay API y guarda todo en el propio dispositivo (IndexedDB), con los mismos botones Exportar/Importar.

### Migrar desde el servidor Python anterior

```bash
cd backend && go run . importar --data ../data \
  --familia ../familia.local.json --usuarios ../usuarios.local.json --documentos ../documentos
```

Importa personas, familias, documentos y usuarios (como `admin`; conservan su contraseña, que pasa a argon2id en su primer login). Los datos van al primer árbol vacío del primer administrador; si no tiene ninguno vacío, se crea el árbol «Mi familia».

### Docker

```bash
docker compose up -d --build
docker compose run --rm genoma-tree crear-usuario <nombre> --rol admin
```

Escucha en `127.0.0.1:8000`; ponlo detrás de un reverse proxy con HTTPS y activa entonces `GT_TRUST_PROXY=1` y `GT_SECURE_COOKIES=1`. Los datos se guardan en `./data`.

### Tests

```bash
cd backend && go test ./...
```

## Ejecutar en local

Requisitos: Go 1.26+ y un navegador moderno.

```bash
./start-server
```

El script compila el backend, lo inicia en `http://127.0.0.1:8000/` con los datos en `./data` y abre el navegador. Para detenerlo, pulsa `Ctrl+C`. La aplicación necesita servirse por HTTP porque carga `familia.json` mediante `fetch`.

## Editar la familia

Los datos viven en la base de datos del servidor (`data/genoma.db`). [`web/familia.json`](web/familia.json) contiene solo datos ficticios y sirve de ejemplo para la demo de GitHub Pages y como semilla del modo local. Su formato:

- `personas`: nodos individuales del árbol.
- `familias`: relación entre padres e hijos.

Selecciona una persona en el árbol y pulsa **Añadir padre o madre** para abrir el formulario. El formulario permite guardar también el **lugar de nacimiento**, la fecha de fallecimiento y el estado de la certificación de nacimiento (`no_solicitado`, `en_proceso` o `solicitado`). Desde la ficha personal puedes pulsar **Editar datos** para actualizar una persona existente. El icono de cada tarjeta indica ese estado: cruz roja, indicador naranja o check verde. Al guardar, el servidor crea un identificador jerárquico o actualiza el registro correspondiente, actualiza `personas` y `familias`, y guarda los cambios en la base de datos SQLite del servidor (`data/genoma.db`, ignorada por Git para no publicar datos personales). `familia.json` solo se usa como ejemplo público en GitHub Pages. Los identificadores representan la posición jerárquica dentro del árbol. Después de guardar cambios, la aplicación los detecta automáticamente mientras está abierta. Los botones de flecha permiten desplegar y ocultar los padres de cada nodo; la opción de añadir padres solo aparece cuando aún no hay dos registrados. Los hermanos directos de la persona raíz se muestran junto a ella y las ramas superiores se centran sobre sus hijos para mantener una lectura natural.

No subas nunca `familia.local.json` ni datos personales a un repositorio público.

## Publicar en GitHub Pages

El workflow [`deploy-pages.yml`](.github/workflows/deploy-pages.yml) se ejecuta en cada push a `main` y también se puede lanzar manualmente desde la pestaña **Actions**.

Para activarlo:

1. Sube el repositorio a GitHub.
2. En **Settings > Pages**, selecciona **GitHub Actions** como fuente de despliegue.
3. Haz push a `main`.
4. GitHub mostrará la URL publicada en la ejecución del workflow y en **Settings > Pages**.

El sitio no requiere compilación: Pages publica la carpeta [`web/`](web) tal cual (en modo local, con los datos de ejemplo).

## App en el móvil (PWA)

La web es instalable como app, sin servidor y sin Android Studio. En el móvil (Chrome/Android), abre la URL de GitHub Pages, menú ⋮ → **Instalar aplicación** (en iPhone: Safari → Compartir → **Añadir a pantalla de inicio**). Funciona sin conexión y guarda los datos en el propio dispositivo; usa **Exportar/Importar** (`.gtree`) para copias de seguridad y para pasar datos entre dispositivos. Requiere HTTPS (Pages lo da).

## Estructura

```text
.
├── backend/            # servidor Go + SQLite (usuarios, árboles, documentos, .gtree)
├── web/                # frontend estático (lo sirve el backend y lo publica Pages)
│   ├── index.html      # árbol
│   ├── login.html
│   ├── cuenta.html     # cuenta, 2FA, árboles, usuarios y auditoría
│   ├── familia.json    # datos de ejemplo
│   ├── manifest.webmanifest, sw.js, icons/   # PWA instalable
│   ├── css/
│   └── js/             # app.js, store.js (datos), gtree.js (zip), login.js, cuenta.js
├── data/               # datos del servidor (ignorado por Git)
├── Dockerfile
├── docker-compose.yml
├── start-server
└── .github/workflows/deploy-pages.yml
```

## Licencia

El repositorio público contiene solo datos de ejemplo. Los datos familiares privados deben permanecer en `familia.local.json` y fuera de GitHub.
