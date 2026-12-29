package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	levelRead = iota
	levelEdit
	levelManage
)

type TreeInfo struct {
	ID        int64  `json:"id"`
	Name      string `json:"nombre"`
	Owner     bool   `json:"propietario"`
	CanEdit   bool   `json:"editar"`
	CanManage bool   `json:"gestionar"`
}

// accessibleTrees lista los árboles de un usuario; un admin ve todos.
// Quien puede editar siempre tiene al menos un árbol propio: si borró el último, se le crea uno vacío.
func (s *Server) accessibleTrees(u *User) ([]TreeInfo, error) {
	if u.Role != "lector" {
		var owned int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM tree_members WHERE user_id = ? AND owner = 1`, u.ID).Scan(&owned); err != nil {
			return nil, err
		}
		if owned == 0 {
			if _, err := s.createTree("Árbol de "+u.Username, u.ID); err != nil {
				return nil, err
			}
		}
	}
	rows, err := s.db.Query(`SELECT t.id, t.name, COALESCE(m.owner,0), COALESCE(m.can_edit,0)
		FROM trees t LEFT JOIN tree_members m ON m.tree_id = t.id AND m.user_id = ?
		WHERE m.user_id IS NOT NULL OR ? ORDER BY COALESCE(m.owner,0) DESC, t.id`, u.ID, u.Role == "admin")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []TreeInfo{}
	for rows.Next() {
		var t TreeInfo
		var owner, edit int
		if err := rows.Scan(&t.ID, &t.Name, &owner, &edit); err != nil {
			return nil, err
		}
		admin := u.Role == "admin"
		t.Owner = owner == 1
		t.CanEdit = admin || (edit == 1 && u.Role != "lector")
		t.CanManage = admin || (t.Owner && u.Role != "lector")
		list = append(list, t)
	}
	return list, rows.Err()
}

func (s *Server) createTree(name string, owner int64) (int64, error) {
	var id int64
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id, err = createTreeTx(tx, name, owner); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func createTreeTx(tx *sql.Tx, name string, owner int64) (int64, error) {
	res, err := tx.Exec(`INSERT INTO trees (name, created_at) VALUES (?,?)`, name, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	_, err = tx.Exec(`INSERT INTO tree_members (tree_id, user_id, can_edit, owner) VALUES (?,?,1,1)`, id, owner)
	return id, err
}

// treeAccess resuelve el árbol de la petición (?arbol=ID, o el primero del usuario)
// y responde 401/403/404 si no hay acceso suficiente.
func (s *Server) treeAccess(w http.ResponseWriter, r *http.Request, level int) (*User, int64) {
	user := s.requireRole(w, r)
	if user == nil {
		return nil, 0
	}
	trees, err := s.accessibleTrees(user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "No se pudieron leer los árboles")
		return nil, 0
	}
	var chosen *TreeInfo
	if raw := r.URL.Query().Get("arbol"); raw != "" {
		id, _ := strconv.ParseInt(raw, 10, 64)
		for i := range trees {
			if trees[i].ID == id {
				chosen = &trees[i]
			}
		}
	} else if len(trees) > 0 {
		chosen = &trees[0]
	}
	if chosen == nil {
		writeError(w, http.StatusNotFound, "Árbol no encontrado")
		return nil, 0
	}
	if (level == levelEdit && !chosen.CanEdit) || (level == levelManage && !chosen.CanManage) {
		writeError(w, http.StatusForbidden, "No tienes permisos para esta operación")
		return nil, 0
	}
	return user, chosen.ID
}

func (s *Server) treeDir(tid int64) string { return filepath.Join(s.docsDir, fmt.Sprintf("t%d", tid)) }

// migrateDocsLayout mueve los documentos antiguos (docs/<persona>/…) a docs/t1/.
func (s *Server) migrateDocsLayout() {
	entries, err := os.ReadDir(s.docsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasSuffix(name, ".importando") || (len(name) > 1 && name[0] == 't' && strings.Trim(name[1:], "0123456789") == "") {
			continue
		}
		if os.MkdirAll(s.treeDir(1), 0o750) == nil {
			_ = os.Rename(filepath.Join(s.docsDir, name), filepath.Join(s.treeDir(1), name))
		}
	}
}

func (s *Server) handleTrees(w http.ResponseWriter, r *http.Request) {
	user := s.requireRole(w, r)
	if user == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		trees, err := s.accessibleTrees(user)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudieron leer los árboles")
			return
		}
		writeJSON(w, http.StatusOK, trees)
	case http.MethodPost:
		if user.Role == "lector" {
			writeError(w, http.StatusForbidden, "No tienes permisos para esta operación")
			return
		}
		var req struct{ Nombre string }
		if !decodeBody(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Nombre)
		if name == "" || len(name) > 80 {
			writeError(w, http.StatusBadRequest, "El nombre debe tener entre 1 y 80 caracteres")
			return
		}
		id, err := s.createTree(name, user.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudo crear el árbol")
			return
		}
		s.audit(user.Username, "arbol.crear", fmt.Sprintf("%d %s", id, name), s.clientIP(r))
		writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
	}
}

func withTreeParam(r *http.Request) {
	q := r.URL.Query()
	q.Set("arbol", r.PathValue("id"))
	r.URL.RawQuery = q.Encode()
}

// handleTree gestiona /api/arboles/{id}: renombrar (PATCH) y borrar (DELETE).
func (s *Server) handleTree(w http.ResponseWriter, r *http.Request) {
	withTreeParam(r)
	user, tid := s.treeAccess(w, r, levelManage)
	if user == nil {
		return
	}
	switch r.Method {
	case http.MethodPatch:
		var req struct{ Nombre string }
		if !decodeBody(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Nombre)
		if name == "" || len(name) > 80 {
			writeError(w, http.StatusBadRequest, "El nombre debe tener entre 1 y 80 caracteres")
			return
		}
		_, _ = s.db.Exec(`UPDATE trees SET name = ? WHERE id = ?`, name, tid)
		s.audit(user.Username, "arbol.renombrar", fmt.Sprintf("%d %s", tid, name), s.clientIP(r))
	case http.MethodDelete:
		if _, err := s.db.Exec(`DELETE FROM trees WHERE id = ?`, tid); err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudo borrar el árbol")
			return
		}
		_ = os.RemoveAll(s.treeDir(tid))
		s.audit(user.Username, "arbol.borrar", strconv.FormatInt(tid, 10), s.clientIP(r))
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleMembers gestiona /api/arboles/{id}/miembros: listar, añadir (POST) y quitar (DELETE ?usuarioId=).
func (s *Server) handleMembers(w http.ResponseWriter, r *http.Request) {
	withTreeParam(r)
	user, tid := s.treeAccess(w, r, levelManage)
	if user == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query(`SELECT u.id, u.username, m.can_edit, m.owner FROM tree_members m JOIN users u ON u.id = m.user_id WHERE m.tree_id = ? ORDER BY m.owner DESC, u.username`, tid)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudieron leer los miembros")
			return
		}
		defer rows.Close()
		type member struct {
			ID          int64  `json:"id"`
			Usuario     string `json:"usuario"`
			Editar      bool   `json:"editar"`
			Propietario bool   `json:"propietario"`
		}
		list := []member{}
		for rows.Next() {
			var m member
			if rows.Scan(&m.ID, &m.Usuario, &m.Editar, &m.Propietario) == nil {
				list = append(list, m)
			}
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodPost:
		var req struct {
			Usuario string
			Editar  bool
		}
		if !decodeBody(w, r, &req) {
			return
		}
		var uid int64
		if err := s.db.QueryRow(`SELECT id FROM users WHERE username = ? AND active = 1`, strings.TrimSpace(req.Usuario)).Scan(&uid); err != nil {
			writeError(w, http.StatusBadRequest, "Usuario no encontrado")
			return
		}
		if _, err := s.db.Exec(`INSERT INTO tree_members (tree_id, user_id, can_edit, owner) VALUES (?,?,?,0)
			ON CONFLICT(tree_id, user_id) DO UPDATE SET can_edit = excluded.can_edit WHERE owner = 0`, tid, uid, req.Editar); err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudo compartir el árbol")
			return
		}
		s.audit(user.Username, "arbol.compartir", fmt.Sprintf("%d con %s (editar=%t)", tid, req.Usuario, req.Editar), s.clientIP(r))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case http.MethodDelete:
		uid, _ := strconv.ParseInt(r.URL.Query().Get("usuarioId"), 10, 64)
		res, err := s.db.Exec(`DELETE FROM tree_members WHERE tree_id = ? AND user_id = ? AND owner = 0`, tid, uid)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "No se pudo quitar al miembro")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeError(w, http.StatusBadRequest, "No se puede quitar a ese miembro")
			return
		}
		s.audit(user.Username, "arbol.descompartir", fmt.Sprintf("%d usuario %d", tid, uid), s.clientIP(r))
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
	}
}
