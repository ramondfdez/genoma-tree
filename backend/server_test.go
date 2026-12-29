package main

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/scrypt"
)

func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Server{db: db, webDir: dir, docsDir: filepath.Join(dir, "documentos")}
	for _, u := range []struct{ name, role string }{{"ana", "admin"}, {"eva", "editor"}, {"leo", "lector"}} {
		if err := s.createUser(u.name, "contrasena-larga", u.role); err != nil {
			t.Fatal(err)
		}
	}
	// el árbol 1 es el de ana; se comparte con eva (edita) y leo (solo lee)
	if err := s.inTx(func(tx *sql.Tx) error {
		if err := insertPerson(tx, 1, "1", Person{"nombre": "Yo", "rol": "yo"}); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO tree_members (tree_id, user_id, can_edit, owner) SELECT 1, id, username = 'eva', 0 FROM users WHERE username IN ('eva','leo')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s, s.routes()
}

func call(t *testing.T, h http.Handler, method, url string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if raw, ok := body.([]byte); ok {
		reader = bytes.NewReader(raw)
	} else {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, url, reader)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func login(t *testing.T, h http.Handler, user string) *http.Cookie {
	t.Helper()
	rec := call(t, h, "POST", "/api/login", map[string]string{"usuario": user, "contrasena": "contrasena-larga"}, nil)
	if rec.Code != 200 {
		t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body)
	}
	return rec.Result().Cookies()[0]
}

func TestRolesAreEnforced(t *testing.T) {
	_, h := newTestServer(t)
	if rec := call(t, h, "GET", "/familia.json?arbol=1", nil, nil); rec.Code != 401 {
		t.Fatalf("sin sesión debe ser 401, fue %d", rec.Code)
	}
	reader, editor := login(t, h, "leo"), login(t, h, "eva")
	edit := map[string]any{"personId": "1", "person": map[string]any{"notas": "hola"}}
	if rec := call(t, h, "PUT", "/api/familia?arbol=1", edit, reader); rec.Code != 403 {
		t.Fatalf("lector no puede editar, fue %d", rec.Code)
	}
	if rec := call(t, h, "PUT", "/api/familia?arbol=1", edit, editor); rec.Code != 200 {
		t.Fatalf("editor sí puede editar, fue %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/familia.json?arbol=1", nil, reader); rec.Code != 200 {
		t.Fatalf("lector puede leer, fue %d", rec.Code)
	}
}

func TestParentsAndSiblings(t *testing.T) {
	_, h := newTestServer(t)
	c := login(t, h, "eva")
	for i := 0; i < 2; i++ {
		if rec := call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"childId": "1", "parent": map[string]any{"nombre": "P"}}, c); rec.Code != 200 {
			t.Fatalf("padre %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"childId": "1", "parent": map[string]any{"nombre": "P"}}, c); rec.Code != 400 {
		t.Fatalf("un tercer padre debe rechazarse, fue %d", rec.Code)
	}
	rec := call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"siblingId": "1", "person": map[string]any{"nombre": "H"}}, c)
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	ids := map[string]bool{}
	for _, p := range tree.Personas {
		ids[p["id"].(string)] = true
	}
	if !ids["11"] || !ids["12"] || !ids["1h1"] || len(tree.Familias) != 1 || len(tree.Familias[0].Hijos) != 2 {
		t.Fatalf("estructura inesperada: %+v", tree)
	}
}

func TestDocumentsAreProtectedAndSandboxed(t *testing.T) {
	_, h := newTestServer(t)
	c := login(t, h, "eva")
	if rec := call(t, h, "POST", "/api/documentos?arbol=1&personId=1&nombre=x.exe", []byte("hola"), c); rec.Code != 400 {
		t.Fatalf("extensión no permitida, fue %d", rec.Code)
	}
	rec := call(t, h, "POST", "/api/documentos?arbol=1&personId=1&tipo=otro&nombre=../../a.txt", []byte("hola"), c)
	if rec.Code != 200 {
		t.Fatalf("subida: %d %s", rec.Code, rec.Body)
	}
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	docs := tree.Personas[0]["documentos"].([]any)
	file := docs[0].(map[string]any)["archivo"].(string)
	if rec := call(t, h, "GET", "/documentos/"+file+"?arbol=1", nil, nil); rec.Code != 401 {
		t.Fatalf("documento sin sesión: %d", rec.Code)
	}
	if rec := call(t, h, "GET", "/documentos/"+file+"?arbol=1", nil, c); rec.Code != 200 || rec.Body.String() != "hola" {
		t.Fatalf("documento con sesión: %d", rec.Code)
	}
	if rec := call(t, h, "GET", "/documentos/..%2Ftest.db?arbol=1", nil, c); rec.Code != 404 {
		t.Fatalf("path traversal: %d", rec.Code)
	}
}

func TestLegacyScryptHashAndLockout(t *testing.T) {
	s, h := newTestServer(t)
	salt := []byte("0123456789abcdef")
	key, _ := scrypt.Key([]byte("clave-antigua-1"), salt, 1<<14, 8, 1, 64)
	legacy := "scrypt$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(key)
	if _, err := s.db.Exec(`INSERT INTO users (username, password_hash, role, created_at) VALUES ('viejo', ?, 'admin', 0)`, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := s.authenticate("viejo", "clave-antigua-1"); err != nil {
		t.Fatalf("hash scrypt heredado debe validar: %v", err)
	}
	var stored string
	_ = s.db.QueryRow(`SELECT password_hash FROM users WHERE username='viejo'`).Scan(&stored)
	if stored == legacy {
		t.Fatal("el hash heredado debe actualizarse a argon2id tras el login")
	}
	for i := 0; i < maxFailures; i++ {
		call(t, h, "POST", "/api/login", map[string]string{"usuario": "ana", "contrasena": "mala"}, nil)
	}
	if rec := call(t, h, "POST", "/api/login", map[string]string{"usuario": "ana", "contrasena": "contrasena-larga"}, nil); rec.Code != 429 {
		t.Fatalf("tras %d fallos debe bloquear, fue %d", maxFailures, rec.Code)
	}
}

func jsonBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func TestTwoFactorFlow(t *testing.T) {
	s, h := newTestServer(t)
	c := login(t, h, "eva")
	start := jsonBody(t, call(t, h, "POST", "/api/cuenta/2fa/iniciar", map[string]string{"contrasena": "contrasena-larga"}, c))
	secret, _ := start["secreto"].(string)
	if secret == "" || start["qr"] == "" {
		t.Fatalf("faltan secreto o QR: %v", start)
	}
	code, _ := totpCode(secret, time.Now().Unix()/totpPeriod)
	enable := jsonBody(t, call(t, h, "POST", "/api/cuenta/2fa/activar", map[string]string{"codigo": code}, c))
	recovery, _ := enable["codigosRecuperacion"].([]any)
	if len(recovery) != 10 {
		t.Fatalf("deben generarse 10 códigos de recuperación: %v", enable)
	}
	creds := map[string]string{"usuario": "eva", "contrasena": "contrasena-larga"}
	rec := call(t, h, "POST", "/api/login", creds, nil)
	if rec.Code != 401 || jsonBody(t, rec)["requiere2fa"] != true {
		t.Fatalf("sin código debe pedir 2FA: %d %s", rec.Code, rec.Body)
	}
	creds["codigo"] = code
	if rec := call(t, h, "POST", "/api/login", creds, nil); rec.Code != 401 {
		t.Fatalf("el mismo código TOTP no puede reutilizarse: %d", rec.Code)
	}
	creds["codigo"] = recovery[0].(string)
	if rec := call(t, h, "POST", "/api/login", creds, nil); rec.Code != 200 {
		t.Fatalf("código de recuperación válido: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "POST", "/api/login", creds, nil); rec.Code != 401 {
		t.Fatalf("el código de recuperación es de un solo uso: %d", rec.Code)
	}
	_ = s
}

func TestAdminUserManagement(t *testing.T) {
	_, h := newTestServer(t)
	admin, editor := login(t, h, "ana"), login(t, h, "eva")
	if rec := call(t, h, "GET", "/api/usuarios", nil, editor); rec.Code != 403 {
		t.Fatalf("un editor no puede listar usuarios: %d", rec.Code)
	}
	if rec := call(t, h, "POST", "/api/usuarios", map[string]string{"usuario": "nuevo", "contrasena": "corta", "rol": "lector"}, admin); rec.Code != 400 {
		t.Fatalf("contraseña corta debe rechazarse: %d", rec.Code)
	}
	if rec := call(t, h, "POST", "/api/usuarios", map[string]string{"usuario": "nuevo", "contrasena": "contrasena-larga", "rol": "lector"}, admin); rec.Code != 201 {
		t.Fatalf("crear usuario: %d %s", rec.Code, rec.Body)
	}
	// ana (id 1) es el único admin: ni puede degradarse ni borrarse
	if rec := call(t, h, "PATCH", "/api/usuarios/1", map[string]string{"rol": "lector"}, admin); rec.Code != 400 {
		t.Fatalf("no puede cambiar su propio rol: %d", rec.Code)
	}
	if rec := call(t, h, "DELETE", "/api/usuarios/1", nil, admin); rec.Code != 400 {
		t.Fatalf("no puede borrarse a sí mismo: %d", rec.Code)
	}
	// desactivar a eva cierra su sesión
	if rec := call(t, h, "PATCH", "/api/usuarios/2", map[string]any{"activo": false}, admin); rec.Code != 200 {
		t.Fatalf("desactivar: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/familia.json?arbol=1", nil, editor); rec.Code != 401 {
		t.Fatalf("la sesión de un usuario desactivado debe caer: %d", rec.Code)
	}
	if rec := call(t, h, "GET", "/api/auditoria", nil, admin); rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("usuario.modificar")) {
		t.Fatalf("auditoría: %d %s", rec.Code, rec.Body)
	}
}

func TestChangePasswordKeepsCurrentSessionOnly(t *testing.T) {
	_, h := newTestServer(t)
	a, b := login(t, h, "leo"), login(t, h, "leo")
	if rec := call(t, h, "POST", "/api/cuenta/contrasena", map[string]string{"actual": "mala", "nueva": "otra-contrasena-1"}, a); rec.Code != 403 {
		t.Fatalf("contraseña actual incorrecta: %d", rec.Code)
	}
	if rec := call(t, h, "POST", "/api/cuenta/contrasena", map[string]string{"actual": "contrasena-larga", "nueva": "otra-contrasena-1"}, a); rec.Code != 200 {
		t.Fatalf("cambio: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/api/sesion", nil, a); rec.Code != 200 {
		t.Fatalf("la sesión actual se conserva: %d", rec.Code)
	}
	if rec := call(t, h, "GET", "/api/sesion", nil, b); rec.Code != 401 {
		t.Fatalf("las demás sesiones se cierran: %d", rec.Code)
	}
}

func TestGtreeRoundTrip(t *testing.T) {
	_, h := newTestServer(t)
	admin, editor := login(t, h, "ana"), login(t, h, "eva")
	call(t, h, "POST", "/api/documentos?arbol=1&personId=1&tipo=otro&nombre=a.txt", []byte("hola"), editor)
	if rec := call(t, h, "GET", "/api/exportar?arbol=1", nil, editor); rec.Code != 403 {
		t.Fatalf("solo admin exporta: %d", rec.Code)
	}
	exported := call(t, h, "GET", "/api/exportar?arbol=1", nil, admin)
	if exported.Code != 200 {
		t.Fatalf("exportar: %d", exported.Code)
	}
	call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"childId": "1", "parent": map[string]string{"nombre": "Extra", "apellidos": "X", "genero": "M"}}, editor)
	if rec := call(t, h, "POST", "/api/importar?arbol=1", exported.Body.Bytes(), editor); rec.Code != 403 {
		t.Fatalf("solo admin importa: %d", rec.Code)
	}
	if rec := call(t, h, "POST", "/api/importar?arbol=1", []byte("no es un zip"), admin); rec.Code != 400 {
		t.Fatalf("zip inválido: %d", rec.Code)
	}
	rec := call(t, h, "POST", "/api/importar?arbol=1", exported.Body.Bytes(), admin)
	if rec.Code != 200 {
		t.Fatalf("importar: %d %s", rec.Code, rec.Body)
	}
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	for _, p := range tree.Personas {
		if p["nombre"] == "Extra" {
			t.Fatal("la importación debe reemplazar el árbol")
		}
	}
	docs := tree.Personas[0]["documentos"].([]any)
	file := docs[0].(map[string]any)["archivo"].(string)
	if rec := call(t, h, "GET", "/documentos/"+file+"?arbol=1", nil, admin); rec.Code != 200 || rec.Body.String() != "hola" {
		t.Fatalf("documento tras importar: %d", rec.Code)
	}
}

func TestImportPlainFamiliaJSON(t *testing.T) {
	_, h := newTestServer(t)
	admin := login(t, h, "ana")
	legacy := `{"_aviso":"x","personas":[{"id":"1","nombre":"A","documentos":[{"id":"d","tipo":"otro","nombre":"a.txt","archivo":"1/d-a.txt","tamano":1}]},{"id":"11","nombre":"B"}],"familias":[{"padres":["11"],"hijos":["1"]}]}`
	rec := call(t, h, "POST", "/api/importar?arbol=1", []byte(legacy), admin)
	if rec.Code != 200 {
		t.Fatalf("importar familia.json: %d %s", rec.Code, rec.Body)
	}
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	if len(tree.Personas) != 2 || len(tree.Familias) != 1 {
		t.Fatalf("árbol inesperado: %+v", tree)
	}
}

func TestAddRootOnlyOnEmptyTree(t *testing.T) {
	s, h := newTestServer(t)
	editor := login(t, h, "eva")
	if rec := call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"root": map[string]string{"nombre": "X", "apellidos": "Y", "genero": "F"}}, editor); rec.Code != 400 {
		t.Fatalf("con personas no debe crear raíz: %d", rec.Code)
	}
	for _, table := range []string{"documents", "families", "people"} {
		_, _ = s.db.Exec("DELETE FROM " + table)
	}
	rec := call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"root": map[string]string{"nombre": "Ana", "apellidos": "Y", "genero": "F"}}, editor)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"rol":"yo"`)) {
		t.Fatalf("crear raíz: %d %s", rec.Code, rec.Body)
	}
}

func TestTreesAreIsolatedAndShareable(t *testing.T) {
	s, h := newTestServer(t)
	if err := s.createUser("noa", "contrasena-larga", "editor"); err != nil {
		t.Fatal(err)
	}
	noa, admin := login(t, h, "noa"), login(t, h, "ana")
	rec := call(t, h, "GET", "/familia.json", nil, noa)
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	if rec.Code != 200 || len(tree.Personas) != 0 {
		t.Fatalf("noa debe empezar con un árbol vacío: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/familia.json?arbol=1", nil, noa); rec.Code != 404 {
		t.Fatalf("noa no debe ver el árbol de ana: %d", rec.Code)
	}
	if rec := call(t, h, "POST", "/api/familia", map[string]any{"root": map[string]string{"nombre": "Noa", "apellidos": "Z", "genero": "F"}}, noa); rec.Code != 200 {
		t.Fatalf("noa crea su raíz: %d %s", rec.Code, rec.Body)
	}
	var tid int64
	_ = s.db.QueryRow(`SELECT tree_id FROM tree_members m JOIN users u ON u.id = m.user_id WHERE u.username = 'noa'`).Scan(&tid)
	url := "/api/arboles/" + strconvI(tid) + "/miembros"
	if rec := call(t, h, "POST", url, map[string]any{"usuario": "leo", "editar": false}, noa); rec.Code != 200 {
		t.Fatalf("noa comparte su árbol: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/familia.json?arbol="+strconvI(tid), nil, login(t, h, "leo")); rec.Code != 200 {
		t.Fatalf("leo debe poder leer lo compartido: %d", rec.Code)
	}
	if rec := call(t, h, "GET", "/api/arboles", nil, admin); !bytes.Contains(rec.Body.Bytes(), []byte("Árbol de noa")) {
		t.Fatalf("el admin ve todos los árboles: %s", rec.Body)
	}
	if rec := call(t, h, "DELETE", "/api/arboles/"+strconvI(tid), nil, login(t, h, "eva")); rec.Code != 404 {
		t.Fatalf("eva no puede borrar árboles ajenos: %d", rec.Code)
	}
}

func strconvI(n int64) string { return strconv.FormatInt(n, 10) }

func TestLegacySingleTreeMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, role TEXT)`,
		`CREATE TABLE people (id TEXT PRIMARY KEY, seq INTEGER, data TEXT)`,
		`CREATE TABLE families (id INTEGER PRIMARY KEY, parents TEXT, children TEXT, marriage TEXT, marriage_place TEXT)`,
		`CREATE TABLE documents (id TEXT PRIMARY KEY, person_id TEXT, tipo TEXT, nombre TEXT, archivo TEXT, tamano INTEGER, created_at INTEGER)`,
		`INSERT INTO users VALUES (1,'ana','admin'),(2,'leo','lector')`,
		`INSERT INTO people VALUES ('1',1,'{"nombre":"Yo"}')`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()
	db, err := openDB(path)
	if err != nil {
		t.Fatalf("migración: %v", err)
	}
	defer db.Close()
	var people, members, owners int
	_ = db.QueryRow(`SELECT (SELECT COUNT(*) FROM people WHERE tree_id = 1), COUNT(*), COALESCE(SUM(owner),0) FROM tree_members WHERE tree_id = 1`).Scan(&people, &members, &owners)
	if people != 1 || members != 2 || owners != 1 {
		t.Fatalf("migración incorrecta: %d personas, %d miembros, %d propietarios", people, members, owners)
	}
}

func TestDeletingLastTreeGivesAFreshEmptyOne(t *testing.T) {
	_, h := newTestServer(t)
	admin := login(t, h, "ana")
	if rec := call(t, h, "DELETE", "/api/arboles/1", nil, admin); rec.Code != 200 {
		t.Fatalf("borrar árbol: %d %s", rec.Code, rec.Body)
	}
	rec := call(t, h, "GET", "/familia.json", nil, admin)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"personas":[]`)) {
		t.Fatalf("tras borrar su único árbol debe tener uno vacío: %d %s", rec.Code, rec.Body)
	}
}

func TestStaticServesOnlyFrontendFiles(t *testing.T) {
	s, h := newTestServer(t)
	_ = os.WriteFile(filepath.Join(s.webDir, "index.html"), []byte("<h1>hola</h1>"), 0o644)
	if rec := call(t, h, "GET", "/", nil, nil); rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("hola")) {
		t.Fatalf("index: %d", rec.Code)
	}
	for _, p := range []string{"/test.db", "/../test.db", "/.git/config", "/documentos"} {
		if rec := call(t, h, "GET", p, nil, nil); rec.Code == 200 {
			t.Fatalf("%s no debe servirse: %d", p, rec.Code)
		}
	}
}

func TestDeletePerson(t *testing.T) {
	_, h := newTestServer(t)
	c := login(t, h, "eva")
	call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"childId": "1", "parent": map[string]any{"nombre": "P"}}, c)
	if rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=1", nil, c); rec.Code != 400 {
		t.Fatalf("no se puede borrar a quien tiene padres, fue %d", rec.Code)
	}
	if rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=nadie", nil, c); rec.Code != 404 {
		t.Fatalf("persona inexistente: %d", rec.Code)
	}
	if rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=11", nil, login(t, h, "leo")); rec.Code != 403 {
		t.Fatalf("un lector no puede borrar, fue %d", rec.Code)
	}
	call(t, h, "POST", "/api/familia?arbol=1", map[string]any{"siblingId": "1", "person": map[string]any{"nombre": "H"}}, c)
	if rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=1h1", nil, c); rec.Code != 200 {
		t.Fatalf("borrar un hermano con padres registrados: %d %s", rec.Code, rec.Body)
	}
	rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=11", nil, c)
	var tree Tree
	_ = json.Unmarshal(rec.Body.Bytes(), &tree)
	if rec.Code != 200 || len(tree.Personas) != 1 || len(tree.Familias) != 1 || len(tree.Familias[0].Padres) != 0 {
		t.Fatalf("borrado inesperado: %d %+v", rec.Code, tree)
	}
	if rec := call(t, h, "DELETE", "/api/familia?arbol=1&personId=1", nil, c); rec.Code != 200 {
		t.Fatalf("borrar la última persona: %d %s", rec.Code, rec.Body)
	}
}
