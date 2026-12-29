package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"
)

const usage = `genoma-tree — servidor self-hosted

Uso:
  genoma-tree serve [--addr :8000] [--data ./data] [--web .]
  genoma-tree crear-usuario <nombre> [--rol admin|editor|lector]
  genoma-tree primer-admin
  genoma-tree reset-2fa <nombre>
  genoma-tree cambiar-contrasena <nombre>
  genoma-tree importar [--familia familia.local.json] [--usuarios usuarios.local.json] [--documentos documentos]

Variables: GT_DATA (directorio de datos), GT_ADDR, GT_WEB, GT_TRUST_PROXY=1, GT_SECURE_COOKIES=1`

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	data := fs.String("data", env("GT_DATA", "./data"), "directorio de datos (SQLite y documentos)")
	addr := fs.String("addr", env("GT_ADDR", "127.0.0.1:8000"), "dirección de escucha")
	web := fs.String("web", env("GT_WEB", "../web"), "directorio con el frontend")
	role := fs.String("rol", "admin", "rol del usuario")
	familia := fs.String("familia", "familia.local.json", "JSON del árbol a importar")
	usuarios := fs.String("usuarios", "usuarios.local.json", "usuarios del servidor Python a importar")
	documentos := fs.String("documentos", "documentos", "directorio de documentos a importar")
	var positional []string
	for len(args) > 0 {
		_ = fs.Parse(args)
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}

	if err := os.MkdirAll(*data, 0o750); err != nil {
		fatal(err)
	}
	db, err := openDB(filepath.Join(*data, "genoma.db"))
	if err != nil {
		fatal(err)
	}
	defer db.Close()
	srv := &Server{db: db, webDir: *web, docsDir: filepath.Join(*data, "documentos"), trustProxy: os.Getenv("GT_TRUST_PROXY") == "1", secure: os.Getenv("GT_SECURE_COOKIES") == "1"}
	srv.migrateDocsLayout()

	switch cmd {
	case "serve":
		var users int
		_ = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users)
		if users == 0 {
			fmt.Println("Aviso: no hay usuarios. Crea uno con: genoma-tree crear-usuario <nombre>")
		}
		fmt.Printf("Escuchando en http://%s\n", *addr)
		fatal(srv.listenAndServe(*addr))
	case "primer-admin":
		var users int
		_ = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users)
		if users > 0 {
			return
		}
		fmt.Println("Primer arranque: crea el administrador.")
		fmt.Print("Nombre de usuario: ")
		name, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		password := readPassword("Contraseña (mín. 10 caracteres): ")
		if password != readPassword("Repite la contraseña: ") {
			fatal(errors.New("las contraseñas no coinciden"))
		}
		fatal(srv.createUser(strings.TrimSpace(name), password, "admin"))
		fmt.Println("Administrador creado")
	case "crear-usuario":
		if len(positional) != 1 {
			fatal(errors.New("indica el nombre de usuario"))
		}
		password := readPassword("Contraseña (mín. 10 caracteres): ")
		if password != readPassword("Repite la contraseña: ") {
			fatal(errors.New("las contraseñas no coinciden"))
		}
		if err := srv.createUser(positional[0], password, *role); err != nil {
			fatal(err)
		}
		fmt.Printf("Usuario '%s' creado con rol %s\n", positional[0], *role)
	case "reset-2fa":
		if len(positional) != 1 {
			fatal(errors.New("indica el nombre de usuario"))
		}
		res, err := db.Exec(`UPDATE users SET totp_secret = NULL, totp_enabled = 0, totp_last_step = 0 WHERE username = ?`, positional[0])
		fatal(err)
		if n, _ := res.RowsAffected(); n == 0 {
			fatal(errors.New("usuario no encontrado"))
		}
		_, _ = db.Exec(`DELETE FROM recovery_codes WHERE user_id = (SELECT id FROM users WHERE username = ?)`, positional[0])
		fmt.Printf("Verificación en dos pasos desactivada para '%s'\n", positional[0])
	case "cambiar-contrasena":
		if len(positional) != 1 {
			fatal(errors.New("indica el nombre de usuario"))
		}
		password := readPassword("Nueva contraseña (mín. 10 caracteres): ")
		fatal(validatePassword(password))
		res, err := db.Exec(`UPDATE users SET password_hash = ? WHERE username = ?`, hashPassword(password), positional[0])
		fatal(err)
		if n, _ := res.RowsAffected(); n == 0 {
			fatal(errors.New("usuario no encontrado"))
		}
		_, _ = db.Exec(`DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username = ?)`, positional[0])
		fmt.Println("Contraseña actualizada y sesiones cerradas")
	case "importar":
		if err := srv.importLegacy(*familia, *usuarios, *documentos); err != nil {
			fatal(err)
		}
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

var stdinReader = bufio.NewReader(os.Stdin)

func readPassword(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		line, err := stdinReader.ReadString('\n')
		if err != nil && line == "" {
			fatal(err)
		}
		return strings.TrimRight(line, "\r\n")
	}
	raw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		fatal(err)
	}
	return string(raw)
}

func fatal(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func toStringSlice(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

// importLegacy migra familia.local.json, usuarios.local.json y documentos/ del servidor Python.
func (s *Server) importLegacy(familyFile, usersFile, docsDir string) error {
	raw, err := os.ReadFile(familyFile)
	if err != nil {
		return err
	}
	var legacy struct {
		Personas []map[string]any `json:"personas"`
		Familias []map[string]any `json:"familias"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return err
	}
	users := map[string]string{}
	if raw, err := os.ReadFile(usersFile); err == nil && json.Unmarshal(raw, &users) == nil {
		for name, hash := range users {
			if _, err := s.db.Exec(`INSERT OR IGNORE INTO users (username, password_hash, role, created_at) VALUES (?,?, 'admin', ?)`, name, hash, time.Now().Unix()); err != nil {
				return err
			}
		}
		fmt.Printf("Importados %d usuarios (rol admin; mantienen su contraseña)\n", len(users))
	}
	var owner int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE role = 'admin' AND active = 1 ORDER BY id LIMIT 1`).Scan(&owner); err != nil {
		return errors.New("no hay ningún administrador; crea uno antes de importar")
	}
	var people, docs, copied int
	var treeName string
	err = s.inTx(func(tx *sql.Tx) error {
		// se usa el primer árbol vacío del admin; si todos tienen datos, se crea «Mi familia»
		var tid int64
		err := tx.QueryRow(`SELECT t.id, t.name FROM trees t JOIN tree_members m ON m.tree_id = t.id
			WHERE m.user_id = ? AND m.owner = 1 AND NOT EXISTS (SELECT 1 FROM people p WHERE p.tree_id = t.id)
			ORDER BY t.id LIMIT 1`, owner).Scan(&tid, &treeName)
		if errors.Is(err, sql.ErrNoRows) {
			treeName = "Mi familia"
			tid, err = createTreeTx(tx, treeName, owner)
		}
		if err != nil {
			return err
		}
		for _, p := range legacy.Personas {
			id := fmt.Sprint(p["id"])
			documentsRaw, _ := p["documentos"].([]any)
			person := Person{}
			for k, v := range p {
				if k != "id" && k != "documentos" {
					person[k] = v
				}
			}
			if err := insertPerson(tx, tid, id, person); err != nil {
				return err
			}
			people++
			for _, item := range documentsRaw {
				d, _ := item.(map[string]any)
				size, _ := d["tamano"].(float64)
				if _, err := tx.Exec(`INSERT INTO documents (id, tree_id, person_id, tipo, nombre, archivo, tamano, created_at) VALUES (?,?,?,?,?,?,?,?)`, fmt.Sprint(d["id"]), tid, id, fmt.Sprint(d["tipo"]), fmt.Sprint(d["nombre"]), fmt.Sprint(d["archivo"]), int64(size), time.Now().Unix()); err != nil {
					return err
				}
				docs++
				if target, ok := s.safeDocPath(tid, fmt.Sprint(d["archivo"])); ok {
					if content, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(fmt.Sprint(d["archivo"])))); err == nil {
						_ = os.MkdirAll(filepath.Dir(target), 0o750)
						if os.WriteFile(target, content, 0o640) == nil {
							copied++
						}
					}
				}
			}
		}
		for _, f := range legacy.Familias {
			family := Family{Padres: toStringSlice(f["padres"]), Hijos: toStringSlice(f["hijos"])}
			family.Matrimonio, _ = f["matrimonio"].(string)
			family.LugarMatrimonio, _ = f["lugarMatrimonio"].(string)
			if err := saveFamily(tx, tid, &family); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("Importadas en «%s» %d personas, %d familias, %d documentos (%d archivos copiados)\n", treeName, people, len(legacy.Familias), docs, copied)
	return nil
}
