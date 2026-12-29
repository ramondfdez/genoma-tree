package main

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

const treeTablesDDL = `
CREATE TABLE IF NOT EXISTS people (
	tree_id INTEGER NOT NULL REFERENCES trees(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	data TEXT NOT NULL,
	PRIMARY KEY (tree_id, id)
);
CREATE TABLE IF NOT EXISTS families (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	tree_id INTEGER NOT NULL REFERENCES trees(id) ON DELETE CASCADE,
	parents TEXT NOT NULL,
	children TEXT NOT NULL,
	marriage TEXT,
	marriage_place TEXT
);
CREATE TABLE IF NOT EXISTS documents (
	id TEXT PRIMARY KEY,
	tree_id INTEGER NOT NULL,
	person_id TEXT NOT NULL,
	tipo TEXT NOT NULL,
	nombre TEXT NOT NULL,
	archivo TEXT NOT NULL,
	tamano INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY (tree_id, person_id) REFERENCES people(tree_id, id) ON DELETE CASCADE
);
`

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'lector' CHECK (role IN ('admin','editor','lector')),
	active INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS trees (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tree_members (
	tree_id INTEGER NOT NULL REFERENCES trees(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	can_edit INTEGER NOT NULL DEFAULT 1,
	owner INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (tree_id, user_id)
);
` + treeTablesDDL + `
CREATE TABLE IF NOT EXISTS recovery_codes (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	code_hash TEXT NOT NULL,
	PRIMARY KEY (user_id, code_hash)
);
CREATE TABLE IF NOT EXISTS audit_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS login_attempts (
	ip TEXT PRIMARY KEY,
	failures INTEGER NOT NULL,
	blocked_until INTEGER NOT NULL
);
`

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	if err := migrateTrees(db); err != nil {
		return nil, err
	}
	return db, nil
}

// migrate añade columnas a bases de datos creadas por versiones anteriores.
func migrate(db *sql.DB) error {
	columns := map[string]string{
		"totp_secret":    "TEXT",
		"totp_enabled":   "INTEGER NOT NULL DEFAULT 0",
		"totp_last_step": "INTEGER NOT NULL DEFAULT 0",
	}
	rows, err := db.Query(`PRAGMA table_info(users)`)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	rows.Close()
	for name, def := range columns {
		if !have[name] {
			if _, err := db.Exec(`ALTER TABLE users ADD COLUMN ` + name + ` ` + def); err != nil {
				return err
			}
		}
	}
	return nil
}

func tableHasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// migrateTrees convierte una base de datos de un único árbol en la de varios árboles:
// los datos existentes pasan al árbol 1 y todos los usuarios actuales son miembros.
func migrateTrees(db *sql.DB) error {
	done, err := tableHasColumn(db, "people", "tree_id")
	if err != nil || done {
		return err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer db.Exec(`PRAGMA foreign_keys = ON`)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	steps := []string{
		`ALTER TABLE documents RENAME TO documents_old`,
		`ALTER TABLE families RENAME TO families_old`,
		`ALTER TABLE people RENAME TO people_old`,
		treeTablesDDL,
	}
	for _, q := range steps {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM people_old`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		copySteps := []string{
			`INSERT INTO trees (id, name, created_at) VALUES (1, 'Mi familia', strftime('%s','now'))`,
			`INSERT INTO people (tree_id, id, seq, data) SELECT 1, id, seq, data FROM people_old`,
			`INSERT INTO families (tree_id, parents, children, marriage, marriage_place) SELECT 1, parents, children, marriage, marriage_place FROM families_old ORDER BY id`,
			`INSERT INTO documents (id, tree_id, person_id, tipo, nombre, archivo, tamano, created_at) SELECT id, 1, person_id, tipo, nombre, archivo, tamano, created_at FROM documents_old`,
			`INSERT INTO tree_members (tree_id, user_id, can_edit, owner) SELECT 1, id, role != 'lector', id = (SELECT MIN(id) FROM users WHERE role = 'admin') FROM users`,
		}
		for _, q := range copySteps {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
	}
	for _, q := range []string{`DROP TABLE documents_old`, `DROP TABLE families_old`, `DROP TABLE people_old`} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}
