#!/usr/bin/env python3
import json
import re
import uuid
from urllib.parse import parse_qs, urlparse
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).parent
DATA_FILE = ROOT / "familia.json"
LOCAL_DATA_FILE = ROOT / "familia.local.json"
DOCS_DIR = ROOT / "documentos"
MAX_DOC_BYTES = 25 * 1024 * 1024
DOC_TYPES = {"nacimiento", "bautismo", "matrimonio", "defuncion", "militar", "censo", "otro"}
DOC_EXTENSIONS = {".pdf", ".jpg", ".jpeg", ".png", ".webp", ".gif", ".tif", ".tiff", ".txt"}


class Handler(SimpleHTTPRequestHandler):
    def do_GET(self):
        if self.path.split("?", 1)[0] == "/familia.json" and LOCAL_DATA_FILE.exists():
            body = LOCAL_DATA_FILE.read_bytes()
            self.send_response(200)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        super().do_GET()

    def do_POST(self):
        if urlparse(self.path).path == "/api/documentos":
            self._upload_document()
            return
        if self.path != "/api/familia":
            self.send_error(404)
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            request = json.loads(self.rfile.read(length))
            if "siblingId" in request:
                self._add_sibling(request)
                return
            child_id = str(request["childId"])
            parent = request["parent"]
            data = self._read_data()
            people = data["personas"]
            families = data["familias"]
            child = next(person for person in people if str(person["id"]) == child_id)
            existing_parent_ids = {str(parent_id) for family in families if child_id in [str(child_id) for child_id in family["hijos"]] for parent_id in family["padres"]}
            if existing_parent_ids and len(existing_parent_ids) >= 2:
                raise ValueError("Esta persona ya tiene dos padres registrados")
            new_id = self._new_parent_id(child_id, people)
            parent["id"] = new_id
            people.append(parent)
            family = next((family for family in families if child_id in [str(child_id) for child_id in family["hijos"]]), None)
            if family:
                family["padres"].append(new_id)
            else:
                families.append({"padres": [new_id], "hijos": [child_id]})
            LOCAL_DATA_FILE.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            self._send_json(data)
        except (KeyError, ValueError, StopIteration, json.JSONDecodeError) as error:
            self._send_json({"error": str(error)}, 400)
        except OSError as error:
            self._send_json({"error": f"No se pudo escribir el JSON: {error}"}, 500)

    def do_PUT(self):
        if self.path != "/api/familia":
            self.send_error(404)
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            request = json.loads(self.rfile.read(length))
            person_id = str(request["personId"])
            updates = request["person"]
            data = self._read_data()
            person = next(person for person in data["personas"] if str(person["id"]) == person_id)
            for field in ("nombre", "apellidos", "genero", "nacimiento", "fallecimiento", "lugarNacimiento", "certificadoNacimiento", "notas"):
                if field in updates:
                    person[field] = updates[field] or None
            family = next((item for item in data["familias"] if person_id in [str(parent) for parent in item["padres"]]), None)
            if family:
                for field in ("matrimonio", "lugarMatrimonio"):
                    if field in updates:
                        if updates[field]:
                            family[field] = updates[field]
                        else:
                            family.pop(field, None)
            LOCAL_DATA_FILE.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            self._send_json(data)
        except (KeyError, ValueError, StopIteration, json.JSONDecodeError) as error:
            self._send_json({"error": str(error)}, 400)
        except OSError as error:
            self._send_json({"error": f"No se pudo escribir el JSON: {error}"}, 500)

    def do_DELETE(self):
        if urlparse(self.path).path != "/api/documentos":
            self.send_error(404)
            return
        try:
            query = parse_qs(urlparse(self.path).query)
            person_id = query["personId"][0]
            doc_id = query["docId"][0]
            data = self._read_data()
            person = next(item for item in data["personas"] if str(item["id"]) == person_id)
            docs = person.get("documentos") or []
            doc = next(item for item in docs if item["id"] == doc_id)
            (DOCS_DIR / doc["archivo"]).unlink(missing_ok=True)
            person["documentos"] = [item for item in docs if item["id"] != doc_id]
            if not person["documentos"]:
                del person["documentos"]
            LOCAL_DATA_FILE.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            self._send_json(data)
        except (KeyError, IndexError, ValueError, StopIteration, json.JSONDecodeError):
            self._send_json({"error": "Documento no encontrado"}, 400)
        except OSError as error:
            self._send_json({"error": f"No se pudo borrar el documento: {error}"}, 500)

    def _upload_document(self):
        try:
            query = parse_qs(urlparse(self.path).query)
            person_id = query["personId"][0]
            doc_type = query.get("tipo", ["otro"])[0]
            if doc_type not in DOC_TYPES:
                raise ValueError("Tipo de documento no válido")
            filename = Path(query.get("nombre", ["documento"])[0]).name
            extension = Path(filename).suffix.lower()
            if extension not in DOC_EXTENSIONS:
                raise ValueError("Formato no admitido. Usa PDF, imagen o texto")
            length = int(self.headers.get("Content-Length", "0"))
            if length <= 0 or length > MAX_DOC_BYTES:
                raise ValueError("El archivo debe pesar entre 1 byte y 25 MB")
            content = self.rfile.read(length)
            data = self._read_data()
            person = next(item for item in data["personas"] if str(item["id"]) == person_id)
            doc_id = uuid.uuid4().hex[:10]
            safe_person = re.sub(r"[^A-Za-z0-9_-]", "_", person_id)
            safe_name = re.sub(r"[^A-Za-z0-9._-]", "_", Path(filename).stem)[:60] or "documento"
            relative = f"{safe_person}/{doc_id}-{safe_name}{extension}"
            target = DOCS_DIR / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(content)
            person.setdefault("documentos", []).append({"id": doc_id, "tipo": doc_type, "nombre": filename, "archivo": relative, "tamano": length})
            LOCAL_DATA_FILE.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            self._send_json(data)
        except (KeyError, IndexError, ValueError, StopIteration, json.JSONDecodeError) as error:
            self._send_json({"error": str(error) or "Petición no válida"}, 400)
        except OSError as error:
            self._send_json({"error": f"No se pudo guardar el documento: {error}"}, 500)

    def _add_sibling(self, request):
        try:
            sibling_id = str(request["siblingId"])
            person = request["person"]
            data = self._read_data()
            people = data["personas"]
            families = data["familias"]
            next(item for item in people if str(item["id"]) == sibling_id)
            family = next((item for item in families if sibling_id in [str(child) for child in item["hijos"]]), None)
            if not family:
                family = {"padres": [], "hijos": [sibling_id]}
                families.append(family)
            taken = {str(item["id"]) for item in people}
            number = 1
            while f"{sibling_id}h{number}" in taken:
                number += 1
            person["id"] = f"{sibling_id}h{number}"
            people.append(person)
            family["hijos"].append(person["id"])
            LOCAL_DATA_FILE.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            self._send_json(data)
        except (KeyError, ValueError, StopIteration, json.JSONDecodeError) as error:
            self._send_json({"error": str(error)}, 400)
        except OSError as error:
            self._send_json({"error": f"No se pudo escribir el JSON: {error}"}, 500)

    def _read_data(self):
        source = LOCAL_DATA_FILE if LOCAL_DATA_FILE.exists() else DATA_FILE
        return json.loads(source.read_text(encoding="utf-8"))

    @staticmethod
    def _new_parent_id(child_id, people):
        prefix = str(child_id)
        candidates = [int(str(person["id"])[len(prefix):]) for person in people if str(person["id"]).startswith(prefix) and str(person["id"])[len(prefix):].isdigit()]
        return prefix + str(max(candidates or [0]) + 1)

    def _send_json(self, payload, status=200):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


ThreadingHTTPServer(("127.0.0.1", 8000), Handler).serve_forever()
