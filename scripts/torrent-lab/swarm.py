"""The parties of the torrent lab: tracker, seed, get, ss-server, ss-client."""
import hmac, http.server, os, socket, sys, tempfile, threading, time

SEEDS = (("11.0.0.2", 42001), ("11.0.0.3", 42002), ("11.0.0.4", 42003))


def tracker():
    # Reached by address: the worst case, a tracker no list knows.
    peers = b"".join(socket.inet_aton(i) + p.to_bytes(2, "big") for i, p in SEEDS)
    body = b"d8:completei3e10:incompletei0e8:intervali60e5:peers%d:" % len(peers) + peers + b"e"

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *a):
            pass

    http.server.ThreadingHTTPServer(("11.0.0.2", 8080), Handler).serve_forever()


def session(listen, enc, tcp, utp):
    import libtorrent as lt

    enc = getattr(lt.enc_policy, enc)
    return lt.session({
        "listen_interfaces": listen, "out_enc_policy": enc, "in_enc_policy": enc,
        "enable_outgoing_tcp": tcp, "enable_incoming_tcp": tcp,
        "enable_outgoing_utp": utp, "enable_incoming_utp": utp,
        "enable_dht": False, "enable_lsd": False, "enable_upnp": False, "enable_natpmp": False,
        "allow_multiple_connections_per_ip": True})


def seed(ip, port):
    import libtorrent as lt

    s = session(f"{ip}:{port}", "pe_enabled", True, True)
    s.add_torrent({"ti": lt.torrent_info("/tmp/t.torrent"), "save_path": "/tmp", "flags": lt.torrent_flags.seed_mode})
    time.sleep(9999)


def get(mode, seconds):
    import libtorrent as lt

    how = {"default": ("pe_enabled", True, True), "encrypted": ("pe_forced", True, True), "encrypted-tcp": ("pe_forced", True, False)}
    s = session("0.0.0.0:0", *how[mode])
    h = s.add_torrent({"ti": lt.torrent_info("/tmp/t.torrent"), "save_path": tempfile.mkdtemp()})
    end = time.time() + int(seconds)
    while time.time() < end and not h.status().is_seeding:
        time.sleep(0.2)
    st = h.status()
    print(st.total_wanted_done * 100 // st.total_wanted)


# Shadowsocks-like: random bytes both ways, silent to anyone without the key.
def seal(n):
    r = os.urandom(n)
    return hmac.digest(b"key", r, "sha256") + r


def ss_server():
    def handle(c):
        try:
            while b := c.recv(4096):
                if len(b) < 33 or hmac.digest(b"key", b[32:], "sha256") != b[:32]:
                    while c.recv(4096):
                        pass
                    return
                c.sendall(seal(300))
        except OSError:
            pass

    s = socket.create_server(("11.0.0.2", 8388))
    while True:
        threading.Thread(target=handle, args=(s.accept()[0],), daemon=True).start()


def ss_client(seconds):
    ok = failed = 0
    end = time.time() + int(seconds)
    while time.time() < end:
        try:
            with socket.create_connection(("11.0.0.2", 8388), 4) as c:
                for _ in range(3):
                    c.sendall(seal(200))
                    if not c.recv(4096):
                        raise OSError("closed")
            ok += 1
        except OSError:
            failed += 1
        time.sleep(0.3)
    print(ok, failed)


{"tracker": tracker, "seed": seed, "get": get, "ss-server": ss_server, "ss-client": ss_client}[sys.argv[1]](*sys.argv[2:])
