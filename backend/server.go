package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxDocBytes = 25 << 20

var (
	docTypes      = map[string]bool{"nacimiento": true, "bautismo": true, "matrimonio": true, "defuncion": true, "militar": true, "censo": true, "otro": true}
	docExtensions = map[string]bool{".pdf": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".tif": true, ".tiff": true, ".txt": true}
	unsafeName    = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	unsafeID      = regexp.MustCompile(`[^A-Za-z0-9_-]`)
	staticTypes   = map[string]bool{".html": true, ".css": true, ".js": true, ".json": true, ".svg": true, ".png": true, ".ico": true, ".webp": true, ".woff2": true, ".webmanifest": true}
)

type Server struct {
	db         *sql.DB
	webDir     string
	docsDir    string
	trustProxy bool
	secure     bool
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/logout", s.handleLogout)
	mux.HandleFunc("/api/sesion", s.handleSession)
	mux.HandleFunc("/api/arboles", s.handleTrees)
	mux.HandleFunc("/api/arboles/{id}", s.handleTree)
	mux.HandleFunc("/api/arboles/{id}/miembros", s.handleMembers)
	mux.HandleFunc("/api/familia", s.handleFamily)
	mux.HandleFunc("/api/documentos", s.handleDocuments)
	mux.HandleFunc("POST /api/cuenta/contrasena", s.handleChangePassword)
	mux.HandleFunc("POST /api/cuenta/2fa/iniciar", s.handleTOTPStart)
	mux.HandleFunc("POST /api/cuenta/2fa/activar", s.handleTOTPEnable)
	mux.HandleFunc("POST /api/cuenta/2fa/desactivar", s.handleTOTPDisable)
	mux.HandleFunc("/api/usuarios", s.handleUsers)
	mux.HandleFunc("/api/usuarios/{id}", s.handleUser)
	mux.HandleFunc("POST /api/usuarios/{id}/2fa/reset", s.handleUser2FAReset)
	mux.HandleFunc("GET /api/auditoria", s.handleAudit)
	mux.HandleFunc("GET /api/exportar", s.handleExport)
	mux.HandleFunc("/api/importar", s.handleImport)
	mux.HandleFunc("/familia.json", s.handleTreeJSON)
	mux.HandleFunc("/documentos/", s.handleDocumentFile)
	mux.HandleFunc("/", s.handleStatic)
	return securityHeaders(s.sameOrigin(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "Origen no permitido"})
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) currentUser(r *http.Request) *User {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	return s.userFromToken(cookie.Value)
}

// requireRole responde 401/403 y devuelve nil si la petición no puede continuar.
func (s *Server) requireRole(w http.ResponseWriter, r *http.Request, roles ...string) *User {
	user := s.currentUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "Sesión no iniciada")
		return nil
	}
	if len(roles) == 0 {
		return user
	}
	for _, role := range roles {
		if user.Role == role {
			return user
		}
	}
	writeError(w, http.StatusForbidden, "No tienes permisos para esta operación")
	return nil
}

func (s *Server) clientIP(r *http.Request) string {
	if s.trustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			return strings.TrimSpace(strings.Split(forwarded, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
		return
	}
	ip := s.clientIP(r)
	if s.blocked(ip) {
		writeError(w, http.StatusTooManyRequests, "Demasiados intentos. Espera unos minutos")
		return
	}
	var req struct {
		Usuario    string `json:"usuario"`
		Contrasena string `json:"contrasena"`
		Codigo     string `json:"codigo"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Petición no válida")
		return
	}
	user, err := s.authenticate(req.Usuario, req.Contrasena)
	if err != nil {
		if errors.Is(err, errBadCredentials) {
			s.registerFailure(ip)
			s.audit(req.Usuario, "login.fallo", "", ip)
			writeError(w, http.StatusUnauthorized, "Usuario o contraseña incorrectos")
		} else {
			writeError(w, http.StatusInternalServerError, "Error interno")
		}
		return
	}
	if user.TOTP {
		if strings.TrimSpace(req.Codigo) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Introduce el código de verificación", "requiere2fa": true})
			return
		}
		if !s.checkSecondFactor(user, req.Codigo) {
			s.registerFailure(ip)
			s.audit(user.Username, "login.fallo", "código 2FA incorrecto", ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Código de verificación incorrecto", "requiere2fa": true})
			return
		}
	}
	s.clearFailures(ip)
	s.audit(user.Username, "login", "", ip)
	s.purgeSessions()
	token, err := s.newSession(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error interno")
		return
	}
	s.setSessionCookie(w, token, int(sessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		s.deleteSession(cookie.Value)
	}
	s.setSessionCookie(w, "", -1)
	writeJSON(w, http.StatusOK, map[string]string{})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	if user := s.currentUser(r); user != nil {
		writeJSON(w, http.StatusOK, user)
		return
	}
	writeError(w, http.StatusUnauthorized, "Sesión no iniciada")
}

func (s *Server) handleTreeJSON(w http.ResponseWriter, r *http.Request) {
	user, tid := s.treeAccess(w, r, levelRead)
	if user == nil {
		return
	}
	s.sendTree(w, tid, http.StatusOK)
}

func (s *Server) sendTree(w http.ResponseWriter, tid int64, status int) {
	tree, err := loadTree(s.db, tid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "No se pudo leer el árbol")
		return
	}
	writeJSON(w, status, tree)
}

func (s *Server) handleFamily(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
		return
	}
	actor, tid := s.treeAccess(w, r, levelEdit)
	if actor == nil {
		return
	}
	if r.Method == http.MethodDelete {
		s.deletePersonRequest(w, r, actor, tid)
		return
	}
	var req struct {
		ChildID   string         `json:"childId"`
		SiblingID string         `json:"siblingId"`
		ParentID  string         `json:"parentId"`
		PersonID  string         `json:"personId"`
		Parent    map[string]any `json:"parent"`
		Person    map[string]any `json:"person"`
		Root      map[string]any `json:"root"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Petición no válida")
		return
	}
	var err error
	switch {
	case r.Method == http.MethodPut && req.PersonID != "" && req.Person != nil:
		err = s.updatePerson(tid, req.PersonID, req.Person)
	case r.Method == http.MethodPost && req.Root != nil:
		err = s.addRoot(tid, req.Root)
	case r.Method == http.MethodPost && req.ParentID != "" && req.Person != nil:
		err = s.addChild(tid, req.ParentID, req.Person)
	case r.Method == http.MethodPost && req.SiblingID != "" && req.Person != nil:
		err = s.addSibling(tid, req.SiblingID, req.Person)
	case r.Method == http.MethodPost && req.ChildID != "" && req.Parent != nil:
		err = s.addParent(tid, req.ChildID, req.Parent)
	default:
		err = errors.New("petición no válida")
	}
	if err != nil {
		status := http.StatusBadRequest
		if !errors.Is(err, errNotFound) && !isUserError(err) {
			status = http.StatusInternalServerError
			err = errors.New("no se pudo guardar")
		}
		writeError(w, status, capitalize(err.Error()))
		return
	}
	s.audit(actor.Username, "arbol."+strings.ToLower(r.Method), fmt.Sprintf("%d: %s", tid, req.ChildID+req.SiblingID+req.ParentID+req.PersonID), s.clientIP(r))
	s.sendTree(w, tid, http.StatusOK)
}

func (s *Server) deletePersonRequest(w http.ResponseWriter, r *http.Request, actor *User, tid int64) {
	id := r.URL.Query().Get("personId")
	files, err := s.deletePerson(tid, id)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNotFound) {
			status = http.StatusNotFound
		} else if !isUserError(err) {
			status = http.StatusInternalServerError
			err = errors.New("no se pudo borrar")
		}
		writeError(w, status, capitalize(err.Error()))
		return
	}
	for _, archivo := range files {
		if target, ok := s.safeDocPath(tid, archivo); ok {
			_ = os.Remove(target)
		}
	}
	s.audit(actor.Username, "persona.eliminar", fmt.Sprintf("%d: %s", tid, id), s.clientIP(r))
	s.sendTree(w, tid, http.StatusOK)
}

func isUserError(err error) bool {
	return strings.HasPrefix(err.Error(), "esta persona") || strings.HasPrefix(err.Error(), "el árbol") || err.Error() == "petición no válida"
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (s *Server) handleDocuments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		actor, tid := s.treeAccess(w, r, levelEdit)
		if actor == nil {
			return
		}
		s.uploadDocument(w, r, actor, tid)
	case http.MethodDelete:
		actor, tid := s.treeAccess(w, r, levelEdit)
		if actor == nil {
			return
		}
		q := r.URL.Query()
		archivo, err := s.removeDocument(tid, q.Get("personId"), q.Get("docId"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "Documento no encontrado")
			return
		}
		if target, ok := s.safeDocPath(tid, archivo); ok {
			_ = os.Remove(target)
		}
		s.audit(actor.Username, "documento.eliminar", fmt.Sprintf("%d: %s/%s", tid, q.Get("personId"), archivo), s.clientIP(r))
		s.sendTree(w, tid, http.StatusOK)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
	}
}

func (s *Server) uploadDocument(w http.ResponseWriter, r *http.Request, actor *User, tid int64) {
	q := r.URL.Query()
	personID := q.Get("personId")
	tipo := q.Get("tipo")
	if tipo == "" {
		tipo = "otro"
	}
	if !docTypes[tipo] {
		writeError(w, http.StatusBadRequest, "Tipo de documento no válido")
		return
	}
	filename := path.Base(strings.ReplaceAll(q.Get("nombre"), `\`, "/"))
	if filename == "." || filename == "/" {
		filename = "documento"
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if !docExtensions[ext] {
		writeError(w, http.StatusBadRequest, "Formato no admitido. Usa PDF, imagen o texto")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > maxDocBytes {
		writeError(w, http.StatusBadRequest, "El archivo debe pesar entre 1 byte y 25 MB")
		return
	}
	content, err := io.ReadAll(io.LimitReader(r.Body, maxDocBytes+1))
	if err != nil || len(content) == 0 || len(content) > maxDocBytes {
		writeError(w, http.StatusBadRequest, "El archivo debe pesar entre 1 byte y 25 MB")
		return
	}
	idBytes := make([]byte, 5)
	_, _ = rand.Read(idBytes)
	docID := hex.EncodeToString(idBytes)
	stem := unsafeName.ReplaceAllString(strings.TrimSuffix(filename, filepath.Ext(filename)), "_")
	if len(stem) > 60 {
		stem = stem[:60]
	}
	if stem == "" {
		stem = "documento"
	}
	relative := unsafeID.ReplaceAllString(personID, "_") + "/" + docID + "-" + stem + ext
	target, ok := s.safeDocPath(tid, relative)
	if !ok {
		writeError(w, http.StatusBadRequest, "Petición no válida")
		return
	}
	if err := s.addDocument(tid, personID, Document{ID: docID, Tipo: tipo, Nombre: filename, Archivo: relative, Tamano: int64(len(content))}); err != nil {
		if errors.Is(err, errNotFound) {
			writeError(w, http.StatusBadRequest, "Persona no encontrada")
		} else {
			writeError(w, http.StatusInternalServerError, "No se pudo guardar el documento")
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err == nil {
		err = os.WriteFile(target, content, 0o640)
	}
	if _, statErr := os.Stat(target); statErr != nil {
		_, _ = s.removeDocument(tid, personID, docID)
		writeError(w, http.StatusInternalServerError, "No se pudo guardar el documento")
		return
	}
	s.audit(actor.Username, "documento.subir", fmt.Sprintf("%d: %s/%s", tid, personID, relative), s.clientIP(r))
	s.sendTree(w, tid, http.StatusOK)
}

func (s *Server) safeDocPath(tid int64, relative string) (string, bool) {
	base, err := filepath.Abs(s.treeDir(tid))
	if err != nil {
		return "", false
	}
	target := filepath.Join(base, filepath.FromSlash(relative))
	if !strings.HasPrefix(target, base+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

func (s *Server) handleDocumentFile(w http.ResponseWriter, r *http.Request) {
	user, tid := s.treeAccess(w, r, levelRead)
	if user == nil {
		return
	}
	relative, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/documentos/"))
	target, ok := s.safeDocPath(tid, relative)
	if info, statErr := os.Stat(target); err != nil || !ok || statErr != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeFile(w, r, target)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	p := path.Clean("/" + r.URL.Path)
	if p == "/" {
		p = "/index.html"
	}
	target := filepath.Join(s.webDir, filepath.FromSlash(p))
	info, err := os.Stat(target)
	if strings.Contains(p, "/.") || !staticTypes[strings.ToLower(path.Ext(p))] || err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, target)
}

func (s *Server) listenAndServe(addr string) error {
	srv := &http.Server{Addr: addr, Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	return srv.ListenAndServe()
}
