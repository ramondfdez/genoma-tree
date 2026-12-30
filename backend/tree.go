package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Person map[string]any

type Family struct {
	ID              int64    `json:"-"`
	Padres          []string `json:"padres"`
	Hijos           []string `json:"hijos"`
	Matrimonio      string   `json:"matrimonio,omitempty"`
	LugarMatrimonio string   `json:"lugarMatrimonio,omitempty"`
}

type Document struct {
	ID      string `json:"id"`
	Tipo    string `json:"tipo"`
	Nombre  string `json:"nombre"`
	Archivo string `json:"archivo"`
	Tamano  int64  `json:"tamano"`
}

type Tree struct {
	Personas []Person `json:"personas"`
	Familias []Family `json:"familias"`
}

var personFields = []string{"nombre", "apellidos", "genero", "nacimiento", "fallecimiento", "lugarNacimiento", "certificadoNacimiento", "notas"}

var errNotFound = errors.New("no encontrado")

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func loadTree(q querier, tid int64) (*Tree, error) {
	tree := &Tree{Personas: []Person{}, Familias: []Family{}}
	docs := map[string][]Document{}
	rows, err := q.Query(`SELECT person_id, id, tipo, nombre, archivo, tamano FROM documents WHERE tree_id = ? ORDER BY created_at, rowid`, tid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var pid string
		var d Document
		if err := rows.Scan(&pid, &d.ID, &d.Tipo, &d.Nombre, &d.Archivo, &d.Tamano); err != nil {
			rows.Close()
			return nil, err
		}
		docs[pid] = append(docs[pid], d)
	}
	rows.Close()

	rows, err = q.Query(`SELECT id, data FROM people WHERE tree_id = ? ORDER BY seq`, tid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			rows.Close()
			return nil, err
		}
		person := Person{}
		if err := json.Unmarshal([]byte(data), &person); err != nil {
			rows.Close()
			return nil, err
		}
		person["id"] = id
		if list := docs[id]; len(list) > 0 {
			person["documentos"] = list
		}
		tree.Personas = append(tree.Personas, person)
	}
	rows.Close()

	rows, err = q.Query(`SELECT id, parents, children, COALESCE(marriage,''), COALESCE(marriage_place,'') FROM families WHERE tree_id = ? ORDER BY id`, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Family
		var parents, children string
		if err := rows.Scan(&f.ID, &parents, &children, &f.Matrimonio, &f.LugarMatrimonio); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(parents), &f.Padres) != nil || json.Unmarshal([]byte(children), &f.Hijos) != nil {
			return nil, errors.New("familia con datos corruptos")
		}
		tree.Familias = append(tree.Familias, f)
	}
	return tree, rows.Err()
}

func cleanPerson(input map[string]any, extra ...string) Person {
	person := Person{}
	for _, field := range append(append([]string{}, personFields...), extra...) {
		if value, ok := input[field]; ok {
			if text, isText := value.(string); isText {
				text = strings.TrimSpace(text)
				if text == "" {
					value = nil
				} else {
					value = text
				}
			}
			person[field] = value
		}
	}
	return person
}

func personExists(q querier, tid int64, id string) bool {
	var found string
	return q.QueryRow(`SELECT id FROM people WHERE tree_id = ? AND id = ?`, tid, id).Scan(&found) == nil
}

func insertPerson(q querier, tid int64, id string, person Person) error {
	var seq int64
	_ = q.QueryRow(`SELECT COALESCE(MAX(seq),0)+1 FROM people WHERE tree_id = ?`, tid).Scan(&seq)
	delete(person, "id")
	delete(person, "documentos")
	data, err := json.Marshal(person)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO people (tree_id, id, seq, data) VALUES (?,?,?,?)`, tid, id, seq, string(data))
	return err
}

func familyOfChild(q querier, tid int64, childID string) (*Family, error) {
	tree, err := loadFamilies(q, tid)
	if err != nil {
		return nil, err
	}
	for i := range tree {
		for _, c := range tree[i].Hijos {
			if c == childID {
				return &tree[i], nil
			}
		}
	}
	return nil, nil
}

func loadFamilies(q querier, tid int64) ([]Family, error) {
	tree, err := loadTree(q, tid)
	if err != nil {
		return nil, err
	}
	return tree.Familias, nil
}

func saveFamily(q querier, tid int64, f *Family) error {
	parents, _ := json.Marshal(f.Padres)
	children, _ := json.Marshal(f.Hijos)
	if f.ID == 0 {
		res, err := q.Exec(`INSERT INTO families (tree_id, parents, children, marriage, marriage_place) VALUES (?,?,?,?,?)`, tid, string(parents), string(children), nullable(f.Matrimonio), nullable(f.LugarMatrimonio))
		if err != nil {
			return err
		}
		f.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := q.Exec(`UPDATE families SET parents = ?, children = ?, marriage = ?, marriage_place = ? WHERE tree_id = ? AND id = ?`, string(parents), string(children), nullable(f.Matrimonio), nullable(f.LugarMatrimonio), tid, f.ID)
	return err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func newParentID(q querier, tid int64, childID string) (string, error) {
	rows, err := q.Query(`SELECT id FROM people WHERE tree_id = ? AND id LIKE ? ESCAPE '\'`, tid, escapeLike(childID)+"%")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	highest := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(id, childID)); err == nil && strings.TrimPrefix(id, childID) == strconv.Itoa(n) && n > highest {
			highest = n
		}
	}
	return fmt.Sprintf("%s%d", childID, highest+1), rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *Server) inTx(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Server) addParent(tid int64, childID string, input map[string]any) error {
	return s.inTx(func(tx *sql.Tx) error {
		if !personExists(tx, tid, childID) {
			return errNotFound
		}
		family, err := familyOfChild(tx, tid, childID)
		if err != nil {
			return err
		}
		if family != nil && len(family.Padres) >= 2 {
			return errors.New("esta persona ya tiene dos padres registrados")
		}
		id, err := newParentID(tx, tid, childID)
		if err != nil {
			return err
		}
		if err := insertPerson(tx, tid, id, cleanPerson(input, "rol")); err != nil {
			return err
		}
		if family == nil {
			family = &Family{Hijos: []string{childID}}
		}
		family.Padres = append(family.Padres, id)
		return saveFamily(tx, tid, family)
	})
}

func (s *Server) addSibling(tid int64, siblingID string, input map[string]any) error {
	return s.inTx(func(tx *sql.Tx) error {
		if !personExists(tx, tid, siblingID) {
			return errNotFound
		}
		family, err := familyOfChild(tx, tid, siblingID)
		if err != nil {
			return err
		}
		if family == nil {
			family = &Family{Padres: []string{}, Hijos: []string{siblingID}}
		}
		id := ""
		for n := 1; ; n++ {
			id = fmt.Sprintf("%sh%d", siblingID, n)
			if !personExists(tx, tid, id) {
				break
			}
		}
		if err := insertPerson(tx, tid, id, cleanPerson(input, "rol")); err != nil {
			return err
		}
		family.Hijos = append(family.Hijos, id)
		return saveFamily(tx, tid, family)
	})
}

func (s *Server) addChild(tid int64, parentID string, input map[string]any) error {
	return s.inTx(func(tx *sql.Tx) error {
		if !personExists(tx, tid, parentID) {
			return errNotFound
		}
		families, err := loadFamilies(tx, tid)
		if err != nil {
			return err
		}
		var family *Family
		for i := range families {
			for _, p := range families[i].Padres {
				if p == parentID {
					family = &families[i]
					break
				}
			}
			if family != nil {
				break
			}
		}
		if family == nil {
			family = &Family{Padres: []string{parentID}, Hijos: []string{}}
		}
		id := ""
		for n := 1; ; n++ {
			id = fmt.Sprintf("%sc%d", parentID, n)
			if !personExists(tx, tid, id) {
				break
			}
		}
		if err := insertPerson(tx, tid, id, cleanPerson(input, "rol")); err != nil {
			return err
		}
		family.Hijos = append(family.Hijos, id)
		return saveFamily(tx, tid, family)
	})
}

func (s *Server) updatePerson(tid int64, personID string, input map[string]any) error {
	return s.inTx(func(tx *sql.Tx) error {
		var raw string
		if err := tx.QueryRow(`SELECT data FROM people WHERE tree_id = ? AND id = ?`, tid, personID).Scan(&raw); err != nil {
			return errNotFound
		}
		person := Person{}
		if err := json.Unmarshal([]byte(raw), &person); err != nil {
			return err
		}
		updates := cleanPerson(input)
		for field, value := range updates {
			person[field] = value
		}
		data, _ := json.Marshal(person)
		if _, err := tx.Exec(`UPDATE people SET data = ? WHERE tree_id = ? AND id = ?`, string(data), tid, personID); err != nil {
			return err
		}
		families, err := loadFamilies(tx, tid)
		if err != nil {
			return err
		}
		for i := range families {
			for _, p := range families[i].Padres {
				if p != personID {
					continue
				}
				if v, ok := input["matrimonio"]; ok {
					families[i].Matrimonio, _ = v.(string)
				}
				if v, ok := input["lugarMatrimonio"]; ok {
					families[i].LugarMatrimonio, _ = v.(string)
				}
				return saveFamily(tx, tid, &families[i])
			}
		}
		return nil
	})
}

func (s *Server) addDocument(tid int64, personID string, d Document) error {
	return s.inTx(func(tx *sql.Tx) error {
		if !personExists(tx, tid, personID) {
			return errNotFound
		}
		_, err := tx.Exec(`INSERT INTO documents (id, tree_id, person_id, tipo, nombre, archivo, tamano, created_at) VALUES (?,?,?,?,?,?,?,?)`, d.ID, tid, personID, d.Tipo, d.Nombre, d.Archivo, d.Tamano, time.Now().Unix())
		return err
	})
}

func (s *Server) removeDocument(tid int64, personID, docID string) (string, error) {
	var archivo string
	err := s.db.QueryRow(`SELECT archivo FROM documents WHERE tree_id = ? AND id = ? AND person_id = ?`, tid, docID, personID).Scan(&archivo)
	if err != nil {
		return "", errNotFound
	}
	_, err = s.db.Exec(`DELETE FROM documents WHERE tree_id = ? AND id = ?`, tid, docID)
	return archivo, err
}

// addRoot crea la primera persona de un árbol vacío.
func (s *Server) addRoot(tid int64, input map[string]any) error {
	return s.inTx(func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM people WHERE tree_id = ?`, tid).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return errors.New("el árbol ya tiene personas")
		}
		person := cleanPerson(input, "rol")
		person["rol"] = "yo"
		return insertPerson(tx, tid, "1", person)
	})
}

// deletePerson borra una persona y devuelve los archivos de sus documentos. Se rechaza si es el único hijo de unos padres registrados, para no dejar la rama de ancestros desconectada.
func (s *Server) deletePerson(tid int64, id string) ([]string, error) {
	var files []string
	err := s.inTx(func(tx *sql.Tx) error {
		if !personExists(tx, tid, id) {
			return errNotFound
		}
		families, err := loadFamilies(tx, tid)
		if err != nil {
			return err
		}
		for _, f := range families {
			if len(f.Padres) > 0 && len(f.Hijos) == 1 && f.Hijos[0] == id {
				return errors.New("esta persona tiene padres registrados; elimina primero a sus padres")
			}
		}
		for i := range families {
			f := &families[i]
			if !slices.Contains(f.Padres, id) && !slices.Contains(f.Hijos, id) {
				continue
			}
			f.Padres = slices.DeleteFunc(f.Padres, func(x string) bool { return x == id })
			f.Hijos = slices.DeleteFunc(f.Hijos, func(x string) bool { return x == id })
			if len(f.Padres) == 0 && len(f.Hijos) == 0 {
				_, err = tx.Exec(`DELETE FROM families WHERE tree_id = ? AND id = ?`, tid, f.ID)
			} else {
				err = saveFamily(tx, tid, f)
			}
			if err != nil {
				return err
			}
		}
		rows, err := tx.Query(`SELECT archivo FROM documents WHERE tree_id = ? AND person_id = ?`, tid, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var archivo string
			if err := rows.Scan(&archivo); err != nil {
				rows.Close()
				return err
			}
			files = append(files, archivo)
		}
		rows.Close()
		_, err = tx.Exec(`DELETE FROM people WHERE tree_id = ? AND id = ?`, tid, id)
		return err
	})
	return files, err
}
