"""Compile the bilingual reverse-proxy examples with the real proxy binaries.

Run offline with NGINX_BIN, CADDY_BIN and OpenSSL available. No server is started.
"""
import os
from pathlib import Path
import re
import socket
import subprocess
import tempfile

docs = Path(__file__).resolve().parents[1]


def block(source, lang, title):
    pattern = rf"^```{lang} \[{title}\]\n(.*?)\n```$"
    return re.search(pattern, source, re.MULTILINE | re.DOTALL).group(1) + "\n"


def check():
    with tempfile.TemporaryDirectory(prefix="watchpost-proxy-docs-") as tmp:
        directory = Path(tmp)
        for name in ("tls", "logs", "caddy-home"):
            (directory / name).mkdir()
        subprocess.run(
            ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-noenc", "-days", "1",
             "-subj", "/CN=watchpost.example.com", "-keyout", "tls/privkey.pem",
             "-out", "tls/fullchain.pem"],
            cwd=tmp, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )
        for locale in ("", "zh/"):
            source = (docs / locale / "guide/installation.md").read_text()
            # Some Nginx builds bind during -t. Test on loopback without claiming public port 443.
            with socket.socket() as selected:
                selected.bind(("127.0.0.1", 0))
                port = selected.getsockname()[1]
            server = block(source, "nginx", "Nginx")
            assert server.count("listen 443 ssl;") == 1
            server = server.replace("listen 443 ssl;", f"listen 127.0.0.1:{port} ssl;")
            (directory / "nginx.conf").write_text("events {}\nhttp {\n" + server + "}\n")
            subprocess.run(
                [os.environ.get("NGINX_BIN", "nginx"), "-p", tmp + "/", "-c",
                 str(directory / "nginx.conf"), "-t"], cwd=tmp, check=True,
            )
            (directory / "Caddyfile").write_text(block(source, "txt", "Caddy"))
            subprocess.run(
                [os.environ.get("CADDY_BIN", "caddy"), "validate", "--config",
                 str(directory / "Caddyfile"), "--adapter", "caddyfile"],
                cwd=tmp, check=True, env={**os.environ, "HOME": str(directory / "caddy-home"),
                                         "XDG_DATA_HOME": str(directory / "caddy-home"),
                                         "XDG_CONFIG_HOME": str(directory / "caddy-home")},
            )
    print("Verified both language editions with Nginx and Caddy.")


if __name__ == "__main__":
    check()
