"""Restricted local adapter to the invest_rogue Web Push API."""
import http.client
import os
import re
import socket
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Bridge(BaseHTTPRequestHandler):
    def log_message(self, *_):
        # Subscription endpoints and browser keys must stay out of logs.
        pass

    def do_GET(self):
        self.forward({"/notifications"})

    def do_POST(self):
        self.forward({"/notifications/subscribe", "/notifications/disable", "/notifications/test"})

    def forward(self, allowed):
        owner = self.headers.get("X-TinyNest-Subscriber", "")
        if self.path not in allowed or not re.fullmatch(r"tinynest_[a-f0-9]{64}", owner):
            self.send_error(404)
            return
        body = None
        if self.command == "POST":
            length = self.headers.get("Content-Length", "")
            if not length.isascii() or not length.isdecimal() or len(length) > 4 or not 0 < int(length) <= 4096:
                self.send_error(400)
                return
            body = self.rfile.read(int(length))
        conn = http.client.HTTPConnection("127.0.0.1", self.server.upstream_port, timeout=6)
        try:
            conn.request(self.command, "/api/wind" + self.path, body, {
                "X-Authenticated-User": owner,
                "X-Paper-Proxy-Secret": self.server.proxy_secret,
                "Origin": self.server.upstream_origin,
                "Content-Type": "application/json",
            })
            response = conn.getresponse()
            payload = response.read(8193)
        except (OSError, http.client.HTTPException):
            self.send_error(502)
            return
        finally:
            conn.close()
        if len(payload) > 8192:
            self.send_error(502)
            return
        self.send_response(response.status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)


def main():
    if int(os.environ.get("LISTEN_PID", "0")) != os.getpid() or os.environ.get("LISTEN_FDS") != "1":
        raise RuntimeError("Start through the systemd Unix socket")
    secret = os.environ.get("PAPER_PROXY_SECRET", "")
    origin = os.environ.get("PAPER_PUBLIC_ORIGIN", "")
    if len(secret) < 32 or not origin.startswith("https://"):
        raise RuntimeError("Invest Rogue proxy configuration is unavailable")
    with ThreadingHTTPServer(("", 0), Bridge, bind_and_activate=False) as server:
        server.socket.close()
        server.socket = socket.socket(fileno=3)
        server.upstream_port = int(os.environ["TINYNEST_INVESTMENT_UPSTREAM_PORT"])
        server.upstream_origin = origin
        server.proxy_secret = secret
        server.serve_forever()


if __name__ == "__main__":
    main()
