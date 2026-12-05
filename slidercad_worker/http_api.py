"""The worker's loopback HTTP API: host and bearer-token checks, body parsing, routing."""

from __future__ import annotations

import hmac
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import re
import secrets
import socketserver
import sys
import traceback
from typing import Any
from urllib.parse import unquote, urlparse

from . import cad_runtime, errors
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


def make_handler(state: WorkerState, auth_token: str | None = None) -> type[BaseHTTPRequestHandler]:
    expected_token = (
        auth_token.strip()
        if isinstance(auth_token, str) and auth_token.strip()
        else os.environ.get("SLIDERCAD_WORKER_TOKEN", "").strip() or secrets.token_hex(32)
    )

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
            body = json.dumps(payload, separators=(",", ":")).encode("utf-8")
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

        def _authorize_and_check_host(self) -> bool:
            hostname = _extract_host_name(self.headers.get("Host", ""))
            if hostname not in ALLOWED_LOOPBACK_HOSTS:
                self._send_json({"ok": False, "error": "forbidden host"}, status=403)
                return False

            auth_hdr = (self.headers.get("Authorization") or "").strip()
            parts = auth_hdr.split(None, 1)
            if len(parts) != 2 or parts[0].lower() != "bearer":
                self._send_json(
                    {"ok": False, "error": "unauthorized"},
                    status=401,
                    headers={"WWW-Authenticate": "Bearer"},
                )
                return False

            supplied = parts[1].strip()
            if not supplied or not hmac.compare_digest(
                supplied.encode("utf-8"),
                expected_token.encode("utf-8"),
            ):
                self._send_json(
                    {"ok": False, "error": "unauthorized"},
                    status=401,
                    headers={"WWW-Authenticate": "Bearer"},
                )
                return False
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

        def do_GET(self) -> None:
            if not self._authorize_and_check_host():
                return
            parsed = urlparse(self.path)
            path = parsed.path
            try:
                if path == "/health":
                    cad_runtime.wait_for_cad_warmup()
                    with state.lock:
                        libs = [
                            {"id": lib["id"], "name": lib["name"], "path": lib["path"]}
                            for lib in state.libraries
                        ]
                    self._send_json(
                        {
                            "ok": True,
                            "python": sys.executable,
                            "python_version": sys.version.split()[0],
                            "build123d": cad_runtime.HAS_BUILD123D,
                            "build123d_version": cad_runtime.package_version("build123d") if cad_runtime.HAS_BUILD123D else "",
                            "build123d_error": cad_runtime.BUILD123D_ERROR,
                            "ocp_tessellate": cad_runtime.HAS_OCP_TESSELLATE,
                            "ocp_tessellate_version": cad_runtime.package_version("ocp_tessellate") if cad_runtime.HAS_OCP_TESSELLATE else "",
                            "libraries": libs,
                        }
                    )
                    return

                if path == "/models":
                    models, lib_errors = state.discover_models()
                    self._send_json({"ok": True, "models": models, "library_errors": lib_errors})
                    return

                m = re.match(r"^/models/(.+)/schema$", path)
                if m:
                    model_id = unquote(m.group(1))
                    self._send_json(state.get_schema(model_id))
                    return

                self._send_json({"ok": False, "error": f"Not found: {path}"}, status=404)
            except errors.HttpError as exc:
                self._send_json({"ok": False, "error": exc.message, **exc.extra}, status=exc.status)
            except Exception as exc:
                self._send_json(
                    {
                        "ok": False,
                        "error": str(exc),
                        "traceback": traceback.format_exc(),
                    },
                    status=500,
                )

        def do_POST(self) -> None:
            if not self._authorize_and_check_host():
                return
            parsed = urlparse(self.path)
            path = parsed.path
            try:
                body = self._read_json()

                if path == "/configure":
                    libraries = body.get("libraries", [])
                    models, lib_errors = state.configure(libraries)
                    self._send_json({"ok": True, "models": models, "library_errors": lib_errors})
                    return

                if path == "/reload":
                    models, lib_errors = state.reload_project()
                    self._send_json({"ok": True, "models": models, "library_errors": lib_errors})
                    return

                m_render = re.match(r"^/models/(.+)/render$", path)
                if m_render:
                    model_id = unquote(m_render.group(1))
                    params = body.get("params", {})
                    if not isinstance(params, dict):
                        raise errors.HttpError(400, "params must be a JSON object")
                    self._send_json(state.render(model_id, params))
                    return

                m_export_name = re.match(r"^/models/(.+)/export-name$", path)
                if m_export_name:
                    model_id = unquote(m_export_name.group(1))
                    params = body.get("params", {})
                    if not isinstance(params, dict):
                        raise errors.HttpError(400, "params must be a JSON object")
                    self._send_json(state.get_export_filename(model_id, params))
                    return

                m_update_defaults = re.match(r"^/models/(.+)/update-defaults$", path)
                if m_update_defaults:
                    model_id = unquote(m_update_defaults.group(1))
                    params = body.get("params", {})
                    if not isinstance(params, dict):
                        raise errors.HttpError(400, "params must be a JSON object")
                    default_preset = body.get("default_preset")
                    if default_preset is not None and not isinstance(default_preset, dict):
                        raise errors.HttpError(400, "default_preset must be a JSON object")
                    component_presets = body.get("component_presets")
                    if component_presets is not None and not isinstance(component_presets, dict):
                        raise errors.HttpError(400, "component_presets must be a JSON object")
                    dry_run = bool(body.get("dry_run", True))
                    expected_sha256 = str(body.get("expected_sha256", "") or "")
                    self._send_json(
                        state.update_defaults(
                            model_id,
                            params,
                            dry_run=dry_run,
                            expected_sha256=expected_sha256,
                            default_preset=default_preset,
                            component_presets=component_presets,
                        )
                    )
                    return

                m_rename = re.match(r"^/models/(.+)/rename$", path)
                if m_rename:
                    model_id = unquote(m_rename.group(1))
                    raw_name = body.get("name")
                    raw_stem = body.get("file_stem")
                    if raw_name is not None and not isinstance(raw_name, str):
                        raise errors.HttpError(400, "name must be a string")
                    if raw_stem is not None and not isinstance(raw_stem, str):
                        raise errors.HttpError(400, "file_stem must be a string")
                    self._send_json(
                        state.rename_model(
                            model_id,
                            name=raw_name,
                            file_stem=raw_stem,
                        )
                    )
                    return

                m_export = re.match(r"^/models/(.+)/export$", path)
                if m_export:
                    model_id = unquote(m_export.group(1))
                    params = body.get("params", {})
                    if not isinstance(params, dict):
                        raise errors.HttpError(400, "params must be a JSON object")
                    fmt = body.get("format", "step")
                    output_path = body.get("output_path", "")
                    quality = body.get("quality", "standard")
                    linear_deflection = body.get("linear_deflection")
                    angular_deflection = body.get("angular_deflection")
                    meta_resp, raw_bytes = state.export(
                        model_id,
                        params,
                        fmt,
                        output_path,
                        quality=quality,
                        linear_deflection=linear_deflection,
                        angular_deflection=angular_deflection,
                    )
                    if meta_resp is not None:
                        self._send_json(meta_resp)
                    else:
                        assert raw_bytes is not None
                        self.send_response(200)
                        self.send_header("Content-Type", "application/octet-stream")
                        self.send_header("Content-Length", str(len(raw_bytes)))
                        self.end_headers()
                        self.wfile.write(raw_bytes)
                    return

                self._send_json({"ok": False, "error": f"Not found: {path}"}, status=404)
            except errors.HttpError as exc:
                self._send_json({"ok": False, "error": exc.message, **exc.extra}, status=exc.status)
            except Exception as exc:
                self._send_json(
                    {
                        "ok": False,
                        "error": str(exc),
                        "traceback": traceback.format_exc(),
                    },
                    status=500,
                )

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
