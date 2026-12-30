# genoma.tree

🌳 A private family tree app for building, exploring, and preserving family history.

genoma.tree is a self-hosted genealogy application with a Go + SQLite backend and a
lightweight vanilla JavaScript frontend. It can also run as a serverless Progressive
Web App (PWA), storing data locally on the device.

The public demo uses fictional sample data. Never upload private family data to a
public repository.

## Screenshots

### Desktop

![genoma.tree desktop view](docs/screenshots/desktop.png)

### Mobile PWA

![genoma.tree mobile view](docs/screenshots/mobile.png)

## Features

- Interactive ancestor and descendant tree with SVG relationship lines.
- Pan and zoom navigation, expandable branches, and responsive mobile layout.
- Person cards with names, dates, relationships, birthplaces, notes, and
  certification status.
- Search by name, surname, or birthplace. Use the search button, `/`, or
  `Ctrl/Cmd + K`.
- Person detail panel with related people and attached documents.
- Add and edit people, parents, and siblings.
- Delete people with confirmation using the context menu or a mobile long press.
- PDF and image documents stored with the relevant person.
- `.gtree` backup and migration format containing tree data and documents.
- Direct import of `familia.json` files.
- PNG image export of the whole tree from the download menu in the header.
- Multiple trees with per-user access and sharing permissions.
- Accounts, roles, password management, TOTP two-factor authentication, and
  audit logging in self-hosted mode.
- Installable PWA that works offline and requires no Android Studio.

## Choose a deployment mode

| Mode | Best for | Storage |
| --- | --- | --- |
| Self-hosted server | Families or teams that need accounts, sharing, and central backups | Go + SQLite on your server |
| Local PWA | Personal use without an exposed server | IndexedDB on the device |

Both modes use the same `.gtree` import/export format, so data can be moved
between them.

## Self-hosted server

Requirements: Go 1.26+ and a modern browser.

```bash
./start-server
```

The script builds and starts the backend at `http://127.0.0.1:8000/`, using
`./data` for the SQLite database and uploaded documents. Stop it with `Ctrl+C`.

To create the first administrator manually:

```bash
cd backend
go run . crear-usuario <username> --rol admin
go run . serve --data ../data --web ..
```

### Users, roles, and security

- `admin`: manage users, trees, permissions, and data.
- `editor`: edit the trees they can access.
- `lector`: read-only access.
- Administrators create and manage additional users from **My account**.
- Users can change their password and enable TOTP 2FA with recovery codes.
- Sessions last 30 days and use hashed tokens with `HttpOnly` and
  `SameSite=Strict` cookies.
- Passwords use Argon2id.
- Failed login attempts are rate-limited.
- Audit events are available to administrators.

Each administrator or editor receives a private tree. Owners can create
additional trees and share them with other users as read-only or editable.
Administrators can access every tree.

For a reverse-proxy deployment, terminate TLS at the proxy and set:

```bash
GT_TRUST_PROXY=1
GT_SECURE_COOKIES=1
```

### Docker

```bash
docker compose up -d --build
docker compose run --rm genoma-tree crear-usuario <username> --rol admin
```

The service listens on `127.0.0.1:8000` and persists data in `./data`.

## Backups and `.gtree` files

`.gtree` is an unencrypted ZIP archive containing:

```text
gtree.json
documentos/...
```

It is the recommended way to move or back up a tree together with its
documents. Importing replaces the selected tree and its documents, so keep an
additional backup before importing.

- On the server, the tree owner or an administrator can use **Export** and
  **Import**.
- In local mode, the same actions are available in the header.
- A `familia.json` file can be imported when starting with an empty tree, but
  it does not contain documents.

The server's complete persistent state is in `data/`. Back up both
`data/genoma.db` and `data/documentos/` when using self-hosted mode.

## Progressive Web App

The static frontend can be installed without a server or Android Studio:

1. Deploy the `web/` directory to GitHub Pages or another HTTPS host.
2. Open the site on Android Chrome and choose **Install app**.
3. On iPhone, use Safari → **Share** → **Add to Home Screen**.

When no backend API is available, the app automatically switches to local mode
and stores the tree in IndexedDB. Use `.gtree` export for backups and to move
data between devices.

## Migrating legacy data

The backend includes a migration command for the previous Python-based storage:

```bash
cd backend
go run . importar --data ../data \
  --familia ../familia.local.json \
  --usuarios ../usuarios.local.json \
  --documentos ../documentos
```

Private legacy files are intentionally ignored by Git.

## Development

Run the backend tests with:

```bash
cd backend
go test ./...
```

GitHub Pages deployment is handled by
[`deploy-pages.yml`](.github/workflows/deploy-pages.yml) on every push to
`main`. The workflow publishes [`web/`](web) without a build step.

## Repository structure

```text
.
├── backend/                 # Go server, SQLite schema, auth, trees, and .gtree
├── web/                     # Static frontend and PWA assets
│   ├── index.html           # Tree view
│   ├── login.html           # Sign-in
│   ├── cuenta.html          # Account, users, trees, 2FA, and audit log
│   ├── familia.json         # Fictional demo data
│   ├── css/                 # Application styles
│   └── js/                  # UI, storage, import/export, and auth modules
├── docs/screenshots/        # Public README screenshots
├── data/                    # Local server data; ignored by Git
├── Dockerfile
├── docker-compose.yml
└── start-server
```

## License and privacy

The repository contains fictional demo data only. Keep private family data,
`familia.local.json`, uploaded documents, and database files outside public
version control.
