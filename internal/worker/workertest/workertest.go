// Package workertest builds worker filesystems for tests that start a stub Python worker.
package workertest

import (
	"io/fs"
	"testing/fstest"
)

// StubFS returns a worker filesystem whose slidercad_worker package runs script as its
// __main__, the way the Manager launches the real worker (`python -m slidercad_worker`).
func StubFS(script string) fs.FS {
	return fstest.MapFS{
		"slidercad_worker/__init__.py": {Data: nil},
		"slidercad_worker/__main__.py": {Data: []byte(script)},
	}
}

// HandlerFS is StubFS for a script that defines only how the stub answers, as a
// `class Handler(StubHandler)` with do_GET and do_POST. The script may use json, os, sys and time.
func HandlerFS(script string) fs.FS {
	return StubFS(stubHandler + script + serveHandler)
}

const stubHandler = `
import json, os, socketserver, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

class StubHandler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def authorized(self):
        """Whether the request carries the worker's token; answers 401 when it does not."""
        if self.headers.get("Authorization", "") == "Bearer " + os.environ["SLIDERCAD_WORKER_TOKEN"]:
            return True
        self.send_json({"ok": False, "error": "unauthorized"}, 401)
        return False

    def read_json(self):
        length = int(self.headers.get("Content-Length", "0") or "0")
        return json.loads(self.rfile.read(length)) if length > 0 else {}

    def send_json(self, obj, status=200):
        body = json.dumps(obj, separators=(",", ":")).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
`

// HTTPServer.server_bind resolves the bound address with socket.getfqdn(), a reverse-DNS lookup
// that can stall for the whole 30s startup timeout on macOS CI runners, so _Server does without.
const serveHandler = `
class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]

srv = _Server(("127.0.0.1", 0), Handler)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
