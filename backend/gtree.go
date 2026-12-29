package main

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Formato .gtree: un zip con gtree.json ({formato, version, personas, familias})
// y los documentos en documentos/<archivo>. Sin cifrar.
const (
	gtreeFormat    = "gtree"
	gtreeVersion   = 1
	maxGtreeBytes  = 512 << 20
	maxGtreeFiles  = 20000
	gtreeJSONLimit = 32 << 20
)

type gtreeManifest struct {
	Formato   string           `json:"formato"`
	Version   int              `json:"version"`
	Exportado string           `json:"exportado,omitempty"`
	Personas  []map[string]any `json:"personas"`
	Familias  []Family         `json:"familias"`
}

func (s *Server) writeGtree(w io.Writer, tid int64) error {
	tree, err := loadTree(s.db, tid)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	manifest, err := zw.Create("gtree.json")
	if err != nil {
		return err
	}
	people := make([]map[string]any, len(tree.Personas))
	for i, p := range tree.Personas {
		people[i] = p
	}
	enc := json.NewEncoder(manifest)
	if err := enc.Encode(gtreeManifest{Formato: gtreeFormat, Version: gtreeVersion, Exportado: time.Now().UTC().Format(time.RFC3339), Personas: people, Familias: tree.Familias}); err != nil {
		return err
	}
	for _, p := range tree.Personas {
		docs, _ := p["documentos"].([]Document)
		for _, d := range docs {
			source, ok := s.safeDocPath(tid, d.Archivo)
			if !ok {
				continue
			}
			content, err := os.ReadFile(source)
			if err != nil {
				continue
			}
			entry, err := zw.Create("documentos/" + d.Archivo)
			if err != nil {
				return err
			}
			if _, err := entry.Write(content); err != nil {
				return err
			}
		}
	}
	return zw.Close()
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	if int64(f.UncompressedSize64) > limit {
		return nil, errors.New("archivo demasiado grande dentro del .gtree")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	content, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil || int64(len(content)) > limit {
		return nil, errors.New("archivo demasiado grande dentro del .gtree")
	}
	return content, nil
}

// replaceFromGtree sustituye todo el árbol y los documentos por el contenido del archivo.
func (s *Server) replaceFromGtree(tid int64, data []byte) (people, docs int, err error) {
	var manifest gtreeManifest
	files := map[string]*zip.File{}
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '{' {
		// familia.json suelto (formato antiguo): sin documentos ni cabecera
		if json.Unmarshal(data, &manifest) != nil || len(manifest.Personas) == 0 {
			return 0, 0, errors.New("el JSON no contiene personas y familias")
		}
		manifest.Formato = gtreeFormat
	} else {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return 0, 0, errors.New("el archivo no es un .gtree ni un familia.json válido")
		}
		if len(zr.File) > maxGtreeFiles {
			return 0, 0, errors.New("el .gtree contiene demasiados archivos")
		}
		var manifestFile *zip.File
		for _, f := range zr.File {
			files[f.Name] = f
			if f.Name == "gtree.json" {
				manifestFile = f
			}
		}
		if manifestFile == nil {
			return 0, 0, errors.New("falta gtree.json en el archivo")
		}
		raw, err := readZipFile(manifestFile, gtreeJSONLimit)
		if err != nil {
			return 0, 0, err
		}
		if json.Unmarshal(raw, &manifest) != nil || manifest.Formato != gtreeFormat {
			return 0, 0, errors.New("gtree.json no es válido")
		}
	}
	if manifest.Version > gtreeVersion {
		return 0, 0, errors.New("el archivo es de una versión más reciente")
	}

	staging := s.treeDir(tid) + ".importando"
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o750); err != nil {
		return 0, 0, err
	}
	defer os.RemoveAll(staging)

	seen := map[string]bool{}
	type docRow struct {
		personID string
		doc      Document
	}
	var rows []docRow
	for _, p := range manifest.Personas {
		id, _ := p["id"].(string)
		if id == "" || seen[id] {
			return 0, 0, errors.New("hay personas sin id o con id repetido")
		}
		seen[id] = true
		list, _ := p["documentos"].([]any)
		for _, item := range list {
			m, _ := item.(map[string]any)
			d := Document{}
			d.ID, _ = m["id"].(string)
			d.Tipo, _ = m["tipo"].(string)
			d.Nombre, _ = m["nombre"].(string)
			d.Archivo, _ = m["archivo"].(string)
			if size, ok := m["tamano"].(float64); ok {
				d.Tamano = int64(size)
			}
			if !docTypes[d.Tipo] {
				d.Tipo = "otro"
			}
			clean := path.Clean(d.Archivo)
			if d.ID == "" || clean != d.Archivo || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || !docExtensions[strings.ToLower(path.Ext(clean))] {
				return 0, 0, fmt.Errorf("documento no válido para la persona %s", id)
			}
			entry := files["documentos/"+d.Archivo]
			if entry == nil {
				continue // documento referenciado pero sin archivo: se omite
			}
			content, err := readZipFile(entry, maxDocBytes)
			if err != nil {
				return 0, 0, err
			}
			target := filepath.Join(staging, filepath.FromSlash(d.Archivo))
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return 0, 0, err
			}
			if err := os.WriteFile(target, content, 0o640); err != nil {
				return 0, 0, err
			}
			d.Tamano = int64(len(content))
			rows = append(rows, docRow{id, d})
		}
	}
	for _, f := range manifest.Familias {
		for _, id := range append(append([]string{}, f.Padres...), f.Hijos...) {
			if !seen[id] {
				return 0, 0, fmt.Errorf("una familia referencia la persona inexistente %s", id)
			}
		}
	}

	err = s.inTx(func(tx *sql.Tx) error {
		for _, table := range []string{"documents", "families", "people"} {
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE tree_id = ?", tid); err != nil {
				return err
			}
		}
		for _, p := range manifest.Personas {
			person := Person{}
			for k, v := range p {
				person[k] = v
			}
			id := person["id"].(string)
			if err := insertPerson(tx, tid, id, person); err != nil {
				return err
			}
		}
		for i := range manifest.Familias {
			manifest.Familias[i].ID = 0
			if err := saveFamily(tx, tid, &manifest.Familias[i]); err != nil {
				return err
			}
		}
		for _, r := range rows {
			if _, err := tx.Exec(`INSERT INTO documents (id, tree_id, person_id, tipo, nombre, archivo, tamano, created_at) VALUES (?,?,?,?,?,?,?,?)`, r.doc.ID, tid, r.personID, r.doc.Tipo, r.doc.Nombre, r.doc.Archivo, r.doc.Tamano, time.Now().Unix()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, errors.New("no se pudo importar: datos inconsistentes")
	}
	_ = os.RemoveAll(s.treeDir(tid))
	if err := os.Rename(staging, s.treeDir(tid)); err != nil {
		return 0, 0, err
	}
	return len(manifest.Personas), len(rows), nil
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	actor, tid := s.treeAccess(w, r, levelManage)
	if actor == nil {
		return
	}
	var buf bytes.Buffer
	if err := s.writeGtree(&buf, tid); err != nil {
		writeError(w, http.StatusInternalServerError, "No se pudo exportar")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="genoma-tree.gtree"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
	s.audit(actor.Username, "arbol.exportar", "", s.clientIP(r))
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Método no permitido")
		return
	}
	actor, tid := s.treeAccess(w, r, levelManage)
	if actor == nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxGtreeBytes+1))
	if err != nil || len(data) > maxGtreeBytes {
		writeError(w, http.StatusBadRequest, "El archivo es demasiado grande")
		return
	}
	people, docs, err := s.replaceFromGtree(tid, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, capitalize(err.Error()))
		return
	}
	s.audit(actor.Username, "arbol.importar", fmt.Sprintf("%d personas, %d documentos", people, docs), s.clientIP(r))
	s.sendTree(w, tid, http.StatusOK)
}
