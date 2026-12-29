package main

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

func (s *Server) audit(actor, action, detail, ip string) {
	_, _ = s.db.Exec(`INSERT INTO audit_log (ts, actor, action, detail, ip) VALUES (?,?,?,?,?)`, time.Now().Unix(), actor, action, detail, ip)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "Petición no válida")
		return false
	}
	return true
}

func currentToken(r *http.Request) string {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		return cookie.Value
	}
	return ""
}

// checkSecondFactor acepta un código TOTP (una sola vez por ventana) o un código de recuperación (de un solo uso).
func (s *Server) checkSecondFactor(u *User, code string) bool {
	if step := verifyTOTP(u.totpSecret, code, time.Now()); step > 0 {
		res, err := s.db.Exec(`UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, u.ID, step)
		if err == nil {
			n, _ := res.RowsAffected()
			return n == 1
		}
		return false
	}
	normalized := strings.ReplaceAll(normalizeRecovery(code), "-", "")
	if len(normalized) != 10 {
		return false
	}
	res, err := s.db.Exec(`DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?`, u.ID, tokenHash(normalized))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

func (s *Server) loadSecondFactor(id int64) (*User, error) {
	u := &User{ID: id}
	var secret sql.NullString
	var enabled int
	err := s.db.QueryRow(`SELECT username, role, active, totp_secret, totp_enabled, totp_last_step FROM users WHERE id = ?`, id).Scan(&u.Username, &u.Role, &u.Active, &secret, &enabled, &u.lastStep)
	u.totpSecret = secret.String
	u.TOTP = enabled == 1
	return u, err
}

func (s *Server) passwordMatches(id int64, password string) bool {
	var hash string
	if s.db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, id).Scan(&hash) != nil {
		return false
	}
	return verifyPassword(password, hash)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user := s.requireRole(w, r)
	if user == nil {
		return
	}
	var req struct{ Actual, Nueva string }
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.passwordMatches(user.ID, req.Actual) {
		writeError(w, http.StatusForbidden, "La contraseña actual no es correcta")
		return
	}
	if err := validatePassword(req.Nueva); err != nil {
		writeError(w, http.StatusBadRequest, capitalize(err.Error()))
		return
	}
	_, err := s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hashPassword(req.Nueva), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, user.ID, tokenHash(currentToken(r)))
	s.audit(user.Username, "cuenta.contrasena", "", s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTOTPStart(w http.ResponseWriter, r *http.Request) {
	user := s.requireRole(w, r)
	if user == nil {
		return
	}
	var req struct{ Contrasena string }
	if !decodeBody(w, r, &req) {
		return
	}
	if !s.passwordMatches(user.ID, req.Contrasena) {
		writeError(w, http.StatusForbidden, "La contraseña no es correcta")
		return
	}
	if user.TOTP {
		writeError(w, http.StatusBadRequest, "La verificación en dos pasos ya está activada")
		return
	}
	secret := newTOTPSecret()
	if _, err := s.db.Exec(`UPDATE users SET totp_secret = ?, totp_enabled = 0 WHERE id = ?`, secret, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	uri := totpURI(user.Username, secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 256)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secreto": secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	user := s.requireRole(w, r)
	if user == nil {
		return
	}
	var req struct{ Codigo string }
	if !decodeBody(w, r, &req) {
		return
	}
	full, err := s.loadSecondFactor(user.ID)
	if err != nil || full.totpSecret == "" || full.TOTP {
		writeError(w, http.StatusBadRequest, "Inicia primero la configuración de la verificación en dos pasos")
		return
	}
	step := verifyTOTP(full.totpSecret, req.Codigo, time.Now())
	if step == 0 {
		writeError(w, http.StatusBadRequest, "El código no es correcto")
		return
	}
	codes := make([]string, 10)
	err = s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET totp_enabled = 1, totp_last_step = ? WHERE id = ?`, step, user.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ?`, user.ID); err != nil {
			return err
		}
		for i := range codes {
			codes[i] = newRecoveryCode()
			if _, err := tx.Exec(`INSERT INTO recovery_codes (user_id, code_hash) VALUES (?,?)`, user.ID, tokenHash(strings.ReplaceAll(codes[i], "-", ""))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	s.audit(user.Username, "cuenta.2fa.activar", "", s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"codigosRecuperacion": codes})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	user := s.requireRole(w, r)
	if user == nil {
		return
	}
	var req struct{ Contrasena, Codigo string }
	if !decodeBody(w, r, &req) {
		return
	}
	full, err := s.loadSecondFactor(user.ID)
	if err != nil || !full.TOTP {
		writeError(w, http.StatusBadRequest, "La verificación en dos pasos no está activada")
		return
	}
	if !s.passwordMatches(user.ID, req.Contrasena) || !s.checkSecondFactor(full, req.Codigo) {
		writeError(w, http.StatusForbidden, "Contraseña o código incorrectos")
		return
	}
	s.clearTOTP(user.ID)
	s.audit(user.Username, "cuenta.2fa.desactivar", "", s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) clearTOTP(id int64) {
	_, _ = s.db.Exec(`UPDATE users SET totp_secret = NULL, totp_enabled = 0, totp_last_step = 0 WHERE id = ?`, id)
	_, _ = s.db.Exec(`DELETE FROM recovery_codes WHERE user_id = ?`, id)
}

type userRow struct {
	User
	Creado int64 `json:"creado"`
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	admin := s.requireRole(w, r, "admin")
	if admin == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query(`SELECT id, username, role, active, totp_enabled, created_at FROM users ORDER BY username`)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Error interno")
			return
		}
		defer rows.Close()
		list := []userRow{}
		for rows.Next() {
			var u userRow
			var active, totp int
			if err := rows.Scan(&u.ID, &u.Username, &u.Role, &active, &totp, &u.Creado); err != nil {
				writeError(w, http.StatusInternalServerError, "Error interno")
				return
			}
			u.Active, u.TOTP = active == 1, totp == 1
			list = append(list, u)
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodPost:
		var req struct{ Usuario, Contrasena, Rol string }
		if !decodeBody(w, r, &req) {
			return
		}
		if req.Rol == "" {
			req.Rol = "lector"
		}
		if err := s.createUser(req.Usuario, req.Contrasena, req.Rol); err != nil {
			writeError(w, http.StatusBadRequest, capitalize(err.Error()))
			return
		}
		s.audit(admin.Username, "usuario.crear", req.Usuario+" ("+req.Rol+")", s.clientIP(r))
		writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
	}
}

var errLastAdmin = errors.New("debe quedar al menos un administrador activo")

func (s *Server) otherActiveAdmins(id int64) int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1 AND id != ?`, id).Scan(&n)
	return n
}

func (s *Server) handleUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireRole(w, r, "admin")
	if admin == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Usuario no válido")
		return
	}
	target, err := s.loadSecondFactor(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "Usuario no encontrado")
		return
	}
	ip := s.clientIP(r)
	switch {
	case r.Method == http.MethodDelete:
		if id == admin.ID {
			writeError(w, http.StatusBadRequest, "No puedes eliminar tu propia cuenta")
			return
		}
		if target.Role == "admin" && target.Active && s.otherActiveAdmins(id) == 0 {
			writeError(w, http.StatusBadRequest, capitalize(errLastAdmin.Error()))
			return
		}
		_, _ = s.db.Exec(`DELETE FROM users WHERE id = ?`, id)
		s.audit(admin.Username, "usuario.eliminar", target.Username, ip)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case r.Method == http.MethodPatch:
		var req struct {
			Rol        *string `json:"rol"`
			Activo     *bool   `json:"activo"`
			Contrasena *string `json:"contrasena"`
		}
		if !decodeBody(w, r, &req) {
			return
		}
		if err := s.applyUserChanges(admin, target, req.Rol, req.Activo, req.Contrasena, ip); err != nil {
			writeError(w, http.StatusBadRequest, capitalize(err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
	}
}

func (s *Server) applyUserChanges(admin, target *User, role *string, active *bool, password *string, ip string) error {
	newRole, newActive := target.Role, target.Active
	if role != nil {
		if *role != "admin" && *role != "editor" && *role != "lector" {
			return errors.New("rol no válido")
		}
		newRole = *role
	}
	if active != nil {
		newActive = *active
	}
	if target.ID == admin.ID && (newRole != target.Role || !newActive) {
		return errors.New("no puedes cambiar tu propio rol ni desactivarte")
	}
	if target.Role == "admin" && target.Active && (newRole != "admin" || !newActive) && s.otherActiveAdmins(target.ID) == 0 {
		return errLastAdmin
	}
	if password != nil {
		if err := validatePassword(*password); err != nil {
			return err
		}
	}
	if err := s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET role = ?, active = ? WHERE id = ?`, newRole, boolToInt(newActive), target.ID); err != nil {
			return err
		}
		if password != nil {
			if _, err := tx.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hashPassword(*password), target.ID); err != nil {
				return err
			}
		}
		if password != nil || !newActive || newRole != target.Role {
			_, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, target.ID)
			return err
		}
		return nil
	}); err != nil {
		return errors.New("no se pudo guardar")
	}
	var changes []string
	if newRole != target.Role {
		changes = append(changes, "rol="+newRole)
	}
	if newActive != target.Active {
		changes = append(changes, "activo="+strconv.FormatBool(newActive))
	}
	if password != nil {
		changes = append(changes, "contraseña restablecida")
	}
	s.audit(admin.Username, "usuario.modificar", target.Username+": "+strings.Join(changes, ", "), ip)
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Server) handleUser2FAReset(w http.ResponseWriter, r *http.Request) {
	admin := s.requireRole(w, r, "admin")
	if admin == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	target, loadErr := s.loadSecondFactor(id)
	if err != nil || loadErr != nil {
		writeError(w, http.StatusNotFound, "Usuario no encontrado")
		return
	}
	s.clearTOTP(id)
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
	s.audit(admin.Username, "usuario.2fa.reset", target.Username, s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if s.requireRole(w, r, "admin") == nil {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limite"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT ts, actor, action, detail, ip FROM audit_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	defer rows.Close()
	type entry struct {
		Fecha   int64  `json:"fecha"`
		Usuario string `json:"usuario"`
		Accion  string `json:"accion"`
		Detalle string `json:"detalle"`
		IP      string `json:"ip"`
	}
	list := []entry{}
	for rows.Next() {
		var e entry
		if rows.Scan(&e.Fecha, &e.Usuario, &e.Accion, &e.Detalle, &e.IP) == nil {
			list = append(list, e)
		}
	}
	writeJSON(w, http.StatusOK, list)
}
