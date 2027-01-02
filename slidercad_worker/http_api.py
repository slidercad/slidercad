"""The worker's HTTP API, served on loopback to the Go app only.

Every request must name a loopback Host and carry the per-launch bearer token Go passes in
SLIDERCAD_WORKER_TOKEN. Bodies are JSON objects of at most 2 MiB. Each route hands its
arguments to one WorkerState method and sends back what that returns.
"""

from __future__ import annotations

import hmac
import json
import re
import socketserver
import sys
import traceback
from collections.abc import Callable
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any
from urllib.parse import unquote, urlparse

from . import cad_warmup, errors, file_refactor, presets
from .state import WorkerState

MAX_REQUEST_BYTES = 2 * 1024 * 1024
ALLOWED_LOOPBACK_HOSTS = {"127.0.0.1", "localhost", "[::1]", "::1"}


def _extract_host_name(host_header: str) -> str:
    raw = (host_header or "").strip().lower()
    if not raw:
        return ""
    if raw.startswith("["):
        end_idx = raw.find("]")
        if end_idx <= 1:
            return ""
        rest = raw[end_idx + 1 :]
        if rest and not (rest.startswith(":") and rest[1:].isdigit()):
            return ""
        return raw[: end_idx + 1]
    if ":" in raw:
        host_part, port_part = raw.rsplit(":", 1)
        if not port_part.isdigit():
            return ""
        return host_part
    return raw


_MODEL_ACTION_RE = re.compile(r"^/models/(.+)/([a-z-]+)$")


def _model_action(path: str) -> tuple[str, str]:
    """Split /models/<model id>/<action> into (model id, action); ("", "") for other paths.

    A model id contains slashes (<library>/<folder>/<name>), so the action is the last segment.
    """
    m = _MODEL_ACTION_RE.match(path)
    if not m:
        return "", ""
    return unquote(m.group(1)), m.group(2)


# On an export that is sent as a file, which has no other place for it: see WorkerState.export.
VIEW_OUTDATED_HEADER = "X-SliderCAD-View-Outdated"

_JSON_TYPE_NAMES = {dict: "a JSON object", str: "a string", list: "a list", bool: "true or false"}


def _optional(body: dict[str, Any], key: str, kind: type) -> Any:
    """body[key] if it is present and of type `kind`, None if absent; 400 for any other type."""
    value = body.get(key)
    if value is not None and not isinstance(value, kind):
        raise errors.HttpError(400, f"{key} must be {_JSON_TYPE_NAMES[kind]}")
    return value


def _params(body: dict[str, Any]) -> dict[str, Any]:
    """The request's parameter values ({} when absent; null is refused like any non-object)."""
    params = body.get("params", {})
    if not isinstance(params, dict):
        raise errors.HttpError(400, "params must be a JSON object")
    return params


def _layout(body: dict[str, Any]) -> str:
    """The export layout the request asks for. Without one, that is always the assembled parts."""
    return _optional(body, "layout", str) or ""


def _spec_presets(body: dict[str, Any]) -> dict[str, dict[str, dict[str, Any]]]:
    """The request's candidate spec presets ({} when absent): group path -> preset key -> values."""
    spec_presets = body.get("spec_presets", {})
    message = "spec_presets must be a JSON object of objects of objects"
    if not isinstance(spec_presets, dict):
        raise errors.HttpError(400, message)
    for group_presets in spec_presets.values():
        if not isinstance(group_presets, dict) or not all(isinstance(v, dict) for v in group_presets.values()):
            raise errors.HttpError(400, message)
    return spec_presets


def _refactor_request(body: dict[str, Any]) -> file_refactor.Request:
    kind = str(body.get("kind", ""))
    if kind not in ("model", "helper", "folder"):
        raise errors.HttpError(400, "kind must be model, helper or folder")
    return file_refactor.Request(
        kind=kind,
        library_id=str(body.get("library_id", "")),
        target=_optional(body, "model_id" if kind == "model" else "rel_path", str) or "",
        name=_optional(body, "name", str),
        new_name=_optional(body, "new_name", str),
        target_library_id=_optional(body, "target_library_id", str),
        target_folder=_optional(body, "target_folder", str),
    )


def _printed(exc: Exception) -> dict[str, str]:
    """What the model printed before it failed, for the answer, if it did."""
    output = errors.output_of(exc)
    return {"output": output} if output else {}


def encoded(payload: dict[str, Any]) -> bytes:
    """An answer as it is sent."""
    return json.dumps(payload, separators=(",", ":")).encode("utf-8")


def make_handler(state: WorkerState, auth_token: str) -> type[BaseHTTPRequestHandler]:
    """Build the request handler class serving `state` to callers that carry `auth_token`."""

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:
            # Keep stdout clean; send logs to stderr.
            sys.stderr.write("[worker] " + (format % args) + "\n")
            sys.stderr.flush()

        def _send_json(
            self,
            payload: dict[str, Any],
            status: int = 200,
            headers: dict[str, str] | None = None,
        ) -> None:
            body = encoded(payload)
            try:
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                if headers:
                    for hk, hv in headers.items():
                        self.send_header(hk, hv)
                self.end_headers()
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                # Client aborted an in-flight superseded request; ignore silently.
                pass

        def _unauthorized(self) -> bool:
            self._send_json(
                {"ok": False, "error": "unauthorized"},
                status=401,
                headers={"WWW-Authenticate": "Bearer"},
            )
            return False

        def _authorize_and_check_host(self) -> bool:
            hostname = _extract_host_name(self.headers.get("Host", ""))
            if hostname not in ALLOWED_LOOPBACK_HOSTS:
                self._send_json({"ok": False, "error": "forbidden host"}, status=403)
                return False

            auth_hdr = (self.headers.get("Authorization") or "").strip()
            parts = auth_hdr.split(None, 1)
            if len(parts) != 2 or parts[0].lower() != "bearer":
                return self._unauthorized()
            supplied = parts[1].strip()
            if not supplied or not hmac.compare_digest(
                supplied.encode("utf-8"),
                auth_token.encode("utf-8"),
            ):
                return self._unauthorized()
            return True

        def _read_json(self) -> dict[str, Any]:
            transfer_encodings = self.headers.get_all("Transfer-Encoding") or []
            if any(te.strip() for te in transfer_encodings):
                raise errors.HttpError(411, "transfer encoding not supported")
            content_lengths = self.headers.get_all("Content-Length") or []
            if len(content_lengths) > 1:
                raise errors.HttpError(400, "duplicate Content-Length header")
            raw_len = content_lengths[0] if content_lengths else None
            if raw_len is None or raw_len.strip() == "":
                return {}
            try:
                length = int(raw_len.strip())
            except ValueError:
                raise errors.HttpError(400, "invalid Content-Length")
            if length < 0:
                raise errors.HttpError(400, "invalid Content-Length")
            if length > MAX_REQUEST_BYTES:
                raise errors.HttpError(413, "request body exceeds 2 MiB limit")
            if length == 0:
                return {}
            raw = self.rfile.read(length)
            if len(raw) != length:
                raise errors.HttpError(400, "incomplete request body")
            try:
                text = raw.decode("utf-8")
                parsed = json.loads(text)
            except UnicodeDecodeError:
                raise errors.HttpError(400, "invalid UTF-8 request body")
            except json.JSONDecodeError:
                raise errors.HttpError(400, "invalid JSON request body")
            if not isinstance(parsed, dict):
                raise errors.HttpError(400, "JSON object expected")
            return parsed

        def _serve(self, route: Callable[[str], None]) -> None:
            """Check the caller, then run `route`, answering any exception it raises as JSON.

            An HttpError carries its own status and message; anything else is a bug or a
            failure in model code, sent as a 500 with its traceback for the UI's error panel.
            """
            if not self._authorize_and_check_host():
                return
            path = urlparse(self.path).path
            try:
                route(path)
            except errors.HttpError as exc:
                body = {"ok": False, "error": exc.message, **exc.extra, **_printed(exc)}
                self._send_json(body, status=exc.status)
            except Exception as exc:
                body = {"ok": False, **_printed(exc)}
                if isinstance(exc, errors.LayoutError):
                    body["stage"] = "layout"
                    exc = exc.original
                body["error"] = str(exc)
                body["traceback"] = "".join(traceback.format_exception(exc))
                summary = errors.describe_build_error(exc)
                if summary:
                    body["summary"] = summary
                self._send_json(body, status=500)

        def _not_found(self, path: str) -> None:
            self._send_json({"ok": False, "error": f"Not found: {path}"}, status=404)

        def do_GET(self) -> None:
            self._serve(self._route_get)

        def do_POST(self) -> None:
            self._serve(self._route_post)

        def _route_get(self, path: str) -> None:
            if path == "/health":
                cad_warmup.wait()
                with state.lock:
                    libs = [{"id": lib["id"], "name": lib["name"], "path": lib["path"]} for lib in state.libraries]
                self._send_json(
                    {
                        "ok": True,
                        "python": sys.executable,
                        "python_version": sys.version.split()[0],
                        "build123d": cad_warmup.HAS_BUILD123D,
                        "build123d_version": cad_warmup.package_version("build123d")
                        if cad_warmup.HAS_BUILD123D
                        else "",
                        "build123d_error": cad_warmup.BUILD123D_ERROR,
                        "ocp_tessellate": cad_warmup.HAS_OCP_TESSELLATE,
                        "ocp_tessellate_version": cad_warmup.package_version("ocp_tessellate")
                        if cad_warmup.HAS_OCP_TESSELLATE
                        else "",
                        "libraries": libs,
                    }
                )
            elif path == "/models":
                self._send_json(state.models_payload(state.discover_models))
            elif _model_action(path)[1] == "schema":
                self._send_json(state.get_schema(_model_action(path)[0]))
            else:
                self._not_found(path)

        def _route_post(self, path: str) -> None:
            body = self._read_json()

            if path == "/configure":
                self._send_json(state.models_payload(lambda: state.configure(body.get("libraries", []))))
                return
            if path == "/reload":
                self._send_json(state.models_payload(state.reload_project))
                return
            if path == "/presets/resolve":
                self._send_json(presets.resolve_all(body))
                return
            if path == "/presets/prepare-save":
                self._send_json(presets.prepare_save(body))
                return
            if path == "/folders/describe":
                self._send_json(
                    state.describe_folder(
                        str(body.get("library_id", "")),
                        str(body.get("path", "")),
                        imports=bool(body.get("imports", True)),
                    )
                )
                return
            if path == "/items/describe-delete":
                self._send_json(
                    state.describe_item_delete(
                        str(body.get("library_id", "")), str(body.get("kind", "")), str(body.get("target", ""))
                    )
                )
                return
            if path == "/items/copy":
                self._send_json(
                    state.copy_item(
                        str(body.get("library_id", "")),
                        str(body.get("kind", "")),
                        str(body.get("target", "")),
                        str(body.get("new_name", "")),
                        _optional(body, "name", str),
                    )
                )
                return
            if path == "/refactor/preview":
                self._send_json(state.preview_refactor(_refactor_request(body)))
                return
            if path == "/refactor/apply":
                self._send_json(
                    state.apply_refactor(_refactor_request(body), _optional(body, "fingerprint", str) or "")
                )
                return
            if path == "/libraries/qualify-imports":
                self._send_json(
                    state.qualify_imports(
                        str(body.get("path", "")),
                        str(body.get("source_library_id", "")),
                        [str(p) for p in _optional(body, "moving", list) or []],
                    )
                )
                return

            model_id, action = _model_action(path)
            if action == "render":
                include_preview = bool(body.get("include_preview", True))
                self._send_json(
                    state.render(
                        model_id,
                        _params(body),
                        include_preview=include_preview,
                        layout=_layout(body),
                        defer_reference=bool(_optional(body, "defer_reference", bool)),
                        known_meshes={str(key) for key in _optional(body, "known_meshes", list) or []},
                        from_scratch=bool(_optional(body, "from_scratch", bool)),
                        build_id=_optional(body, "build_id", str) or "",
                    )
                )
            elif action == "close":
                self._send_json(state.close_model(model_id))
            elif action == "inspect":
                index_raw = body.get("index")
                if isinstance(index_raw, bool) or not isinstance(index_raw, int):
                    raise errors.HttpError(400, "index must be a non-negative integer")
                self._send_json(
                    state.inspect_selection(
                        model_id,
                        _params(body),
                        part_id=_optional(body, "part_id", str) or "",
                        kind=_optional(body, "kind", str) or "",
                        index=index_raw,
                        layout=_layout(body),
                    )
                )
            elif action == "dynamic":
                self._send_json(state.evaluate_dynamic(model_id, _params(body), _spec_presets(body)))
            elif action == "export-name":
                self._send_json(state.get_export_filename(model_id, _params(body), layout=_layout(body)))
            elif action == "update-defaults":
                self._send_json(
                    state.update_defaults(
                        model_id,
                        _params(body),
                        dry_run=bool(body.get("dry_run", True)),
                        expected_sha256=str(body.get("expected_sha256", "") or ""),
                        component_presets=_optional(body, "component_presets", dict),
                    )
                )
            elif action == "rename":
                self._send_json(
                    state.rename_model(
                        model_id,
                        name=_optional(body, "name", str),
                        file_stem=_optional(body, "file_stem", str),
                    )
                )
            elif action == "export":
                self._export(model_id, body)
            else:
                self._not_found(path)

        def _export(self, model_id: str, body: dict[str, Any]) -> None:
            """Export to output_path or output_dir when given (answering with the paths), else send the bytes:
            of the one file, or of a zip when each part gets its own.
            """
            separate_files = bool(_optional(body, "separate_files", bool))
            info, raw_bytes = state.export(
                model_id,
                _params(body),
                body.get("format", "step"),
                body.get("output_path", ""),
                quality=body.get("quality", "standard"),
                linear_deflection=body.get("linear_deflection"),
                angular_deflection=body.get("angular_deflection"),
                layout=_layout(body),
                parts=_optional(body, "parts", list),
                separate_files=separate_files,
                output_dir=_optional(body, "output_dir", str) or "",
                replace_existing=bool(_optional(body, "replace_existing", bool)),
                stem_override=_optional(body, "stem_override", str) or "",
            )
            if raw_bytes is None:
                assert info is not None
                self._send_json(info)
                return
            self.send_response(200)
            if info and info.get("view_outdated"):
                self.send_header(VIEW_OUTDATED_HEADER, "1")
            self.send_header("Content-Type", "application/zip" if separate_files else "application/octet-stream")
            self.send_header("Content-Length", str(len(raw_bytes)))
            self.end_headers()
            self.wfile.write(raw_bytes)

    return Handler


class LoopbackThreadingHTTPServer(ThreadingHTTPServer):
    """ThreadingHTTPServer that skips socket.getfqdn() reverse-DNS lookup on bind."""

    # socketserver's default of 5 is too small: the Go supervisor can open a burst of
    # connections (one per concurrent render/schema/preset request) faster than
    # serve_forever() accepts them, and a full accept backlog is refused outright
    # (WSAECONNREFUSED on Windows) rather than queued.
    request_queue_size = 128

    def server_bind(self) -> None:
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)
