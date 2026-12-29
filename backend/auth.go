package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/scrypt"
)

const (
	sessionCookie  = "gt_sesion"
	sessionTTL     = 30 * 24 * time.Hour
	maxFailures    = 5
	lockoutTime    = 5 * time.Minute
	minPasswordLen = 10
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{2,40}$`)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"usuario"`
	Role     string `json:"rol"`
	Active   bool   `json:"activo"`
	TOTP     bool   `json:"dobleFactor"`

	totpSecret string
	lastStep   int64
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return fmt.Sprintf("argon2id$%s$%s", base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// verifyPassword acepta argon2id (nuevo) y scrypt$salt$digest en hex (formato del servidor Python anterior).
func verifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 {
		return false
	}
	switch parts[0] {
	case "argon2id":
		salt, err1 := base64.RawStdEncoding.DecodeString(parts[1])
		want, err2 := base64.RawStdEncoding.DecodeString(parts[2])
		if err1 != nil || err2 != nil {
			return false
		}
		return subtle.ConstantTimeCompare(argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32), want) == 1
	case "scrypt":
		salt, err1 := hex.DecodeString(parts[1])
		want, err2 := hex.DecodeString(parts[2])
		if err1 != nil || err2 != nil {
			return false
		}
		got, err := scrypt.Key([]byte(password), salt, 1<<14, 8, 1, len(want))
		return err == nil && subtle.ConstantTimeCompare(got, want) == 1
	}
	return false
}

func validatePassword(password string) error {
	if len(password) < minPasswordLen {
		return fmt.Errorf("la contraseña debe tener al menos %d caracteres", minPasswordLen)
	}
	return nil
}

func (s *Server) createUser(username, password, role string) error {
	if !usernameRe.MatchString(username) {
		return errors.New("usuario no válido: usa 2-40 letras, números, '.', '_' o '-'")
	}
	if role != "admin" && role != "editor" && role != "lector" {
		return errors.New("rol no válido")
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO users (username, password_hash, role, created_at) VALUES (?,?,?,?)`, username, hashPassword(password), role, time.Now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return errors.New("ese usuario ya existe")
		}
		return err
	}
	if role != "lector" {
		uid, _ := res.LastInsertId()
		if _, err := createTreeTx(tx, "Árbol de "+username, uid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Server) authenticate(username, password string) (*User, error) {
	var (
		u      User
		hash   string
		active int
		secret sql.NullString
		totp   int
	)
	err := s.db.QueryRow(`SELECT id, username, role, active, password_hash, totp_secret, totp_enabled, totp_last_step FROM users WHERE username = ?`, username).Scan(&u.ID, &u.Username, &u.Role, &active, &hash, &secret, &totp, &u.lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		verifyPassword(password, "argon2id$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA") // iguala el tiempo de respuesta
		return nil, errBadCredentials
	}
	if err != nil {
		return nil, err
	}
	if !verifyPassword(password, hash) || active == 0 {
		return nil, errBadCredentials
	}
	u.Active = true
	u.TOTP = totp == 1
	u.totpSecret = secret.String
	if strings.HasPrefix(hash, "scrypt$") {
		_, _ = s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hashPassword(password), u.ID)
	}
	return &u, nil
}

var errBadCredentials = errors.New("usuario o contraseña incorrectos")

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Server) newSession(userID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now()
	_, err := s.db.Exec(`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?,?,?,?)`, tokenHash(token), userID, now.Unix(), now.Add(sessionTTL).Unix())
	return token, err
}

func (s *Server) userFromToken(token string) *User {
	var u User
	var active, totp int
	err := s.db.QueryRow(`SELECT u.id, u.username, u.role, u.active, u.totp_enabled FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash(token), time.Now().Unix()).Scan(&u.ID, &u.Username, &u.Role, &active, &totp)
	if err != nil || active == 0 {
		return nil
	}
	u.Active = true
	u.TOTP = totp == 1
	return &u
}

func (s *Server) deleteSession(token string) {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash(token))
}

func (s *Server) purgeSessions() {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix())
}

func (s *Server) blocked(ip string) bool {
	var failures int
	var until int64
	err := s.db.QueryRow(`SELECT failures, blocked_until FROM login_attempts WHERE ip = ?`, ip).Scan(&failures, &until)
	return err == nil && failures >= maxFailures && until > time.Now().Unix()
}

func (s *Server) registerFailure(ip string) {
	until := time.Now().Add(lockoutTime).Unix()
	_, _ = s.db.Exec(`INSERT INTO login_attempts (ip, failures, blocked_until) VALUES (?,1,?) ON CONFLICT(ip) DO UPDATE SET failures = CASE WHEN blocked_until < ? THEN 1 ELSE failures + 1 END, blocked_until = ?`, ip, until, time.Now().Unix(), until)
}

func (s *Server) clearFailures(ip string) {
	_, _ = s.db.Exec(`DELETE FROM login_attempts WHERE ip = ?`, ip)
}
