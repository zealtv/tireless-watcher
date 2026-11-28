#!/usr/bin/env python3
"""Capture the demo map (scripts/demo-server.sh up must have run) as a PNG.

Attaches a pty client to the twdemo server so the map has a terminal, opens the map,
dismisses its first-launch help, opens the sidebar, fits the view, reads the map's
screen with `tmux capture-pane -e`, draws it as HTML and screenshots that with headless
Chrome. Usage: scripts/demo-capture.py OUT.png   (env: COLS, ROWS, CHROME)
"""
import fcntl, html, os, pty, re, select, struct, subprocess, sys, tempfile, termios, threading, time, unicodedata

out = sys.argv[1]
cols, rows = int(os.environ.get("COLS", 150)), int(os.environ.get("ROWS", 44))
chrome = os.environ.get("CHROME", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
D = os.environ.get("TW_DEMO_DIR", os.path.join(os.environ.get("TMPDIR", "/tmp"), "twdemo"))
T = ["tmux", "-L", "twdemo"]
env = dict(os.environ, XDG_STATE_HOME=D + "/state")

def tmux(*a): return subprocess.run(T + list(a), capture_output=True, text=True).stdout

pid, fd = pty.fork()
if pid == 0:
    os.execvp("tmux", T + ["attach", "-t", "demo"])
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
stop = False
def drain():
    while not stop:
        r, _, _ = select.select([fd], [], [], 0.2)
        if r:
            try: os.read(fd, 65536)
            except OSError: return
threading.Thread(target=drain, daemon=True).start()
time.sleep(1)
tmux("select-window", "-t", "demo:shell")
tmux("send-keys", "-t", "demo:shell", f"clear; XDG_STATE_HOME='{D}/state' '{D}/tireless-watcher'", "Enter")
try:
    time.sleep(4)
    host = next(s for s in tmux("list-sessions", "-F", "#{session_name}").split() if s.startswith("tw-map"))
    for k in ("Escape", "s", "f"):          # close the help, open the sidebar, fit all cards
        tmux("send-keys", "-t", host, k)
        time.sleep(1.5)
    time.sleep(2)
    raw = tmux("capture-pane", "-e", "-p", "-t", host)
finally:                                    # never leave the demo server running
    stop = True
    tmux("kill-server")

PAL = ["#000000","#cd3131","#0dbc79","#e5e510","#2472c8","#bc3fbc","#11a8cd","#e5e5e5",
       "#666666","#f14c4c","#23d18b","#f5f543","#3b8eea","#d670d6","#29b8db","#ffffff"]
def c256(n):
    if n < 16: return PAL[n]
    if n < 232:
        n -= 16; v = [0, 95, 135, 175, 215, 255]
        return "#%02x%02x%02x" % (v[n // 36], v[n // 6 % 6], v[n % 6])
    g = 8 + (n - 232) * 10
    return "#%02x%02x%02x" % (g, g, g)

def render(raw):
    lines = []
    fg = bg = None; bold = dim = rev = ul = False
    for line in raw.split("\n"):
        spans = []; i = 0
        while i < len(line):
            m = re.match(r"\x1b\[([0-9;:]*)m", line[i:])
            if m:
                p = [int(x) if x else 0 for x in re.split("[;:]", m.group(1))] or [0]
                j = 0
                while j < len(p):
                    c = p[j]
                    if c == 0: fg = bg = None; bold = dim = rev = ul = False
                    elif c == 1: bold = True
                    elif c == 2: dim = True
                    elif c == 4: ul = True
                    elif c == 7: rev = True
                    elif c == 22: bold = dim = False
                    elif c == 24: ul = False
                    elif c == 27: rev = False
                    elif 30 <= c <= 37: fg = PAL[c - 30]
                    elif 90 <= c <= 97: fg = PAL[c - 82]
                    elif 40 <= c <= 47: bg = PAL[c - 40]
                    elif 100 <= c <= 107: bg = PAL[c - 92]
                    elif c == 39: fg = None
                    elif c == 49: bg = None
                    elif c in (38, 48) and j + 1 < len(p):
                        if p[j + 1] == 5 and j + 2 < len(p): col = c256(p[j + 2]); j += 2
                        elif p[j + 1] == 2 and j + 4 < len(p): col = "#%02x%02x%02x" % tuple(p[j + 2:j + 5]); j += 4
                        else: col = None
                        if c == 38: fg = col
                        else: bg = col
                    j += 1
                i += m.end(); continue
            m = re.match(r"\x1b\[[0-9;?]*[A-Za-z]", line[i:])
            if m: i += m.end(); continue
            ch = line[i]; i += 1
            f, b = (bg or "#1e1e1e", fg or "#d4d4d4") if rev else (fg, bg)
            st = []
            if f: st.append("color:" + f)
            if b: st.append("background:" + b)
            if bold: st.append("font-weight:bold")
            if dim: st.append("opacity:.6")
            if ul: st.append("text-decoration:underline")
            w = 2 if unicodedata.east_asian_width(ch) in "WF" else 1
            if w == 2: st.append("display:inline-block;width:2ch;text-align:center;overflow:visible")
            spans.append(f'<span style="{";".join(st)}">{html.escape(ch)}</span>' if st else html.escape(ch))
        lines.append("".join(spans))
    return "\n".join(lines)

body = render(raw)
page = f"""<!doctype html><meta charset=utf-8><style>
body{{margin:0;background:#1e1e1e}}
pre{{margin:0;padding:14px 18px;color:#d4d4d4;background:#1e1e1e;font:15px/1.25 Menlo,'SF Mono',monospace;width:{cols}ch;box-sizing:content-box}}
</style><pre>{body}</pre>"""
tmp = tempfile.mkdtemp(dir=D if os.path.isdir(D) else None)
path = os.path.join(tmp, "map.html")
open(path, "w").write(page)
open(os.path.join(tmp, "map.ansi"), "w").write(raw)
w, h = int(cols * 9.03 + 40), int(rows * 18.75 + 32)
subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=2",
                f"--window-size={w},{h}", f"--screenshot={os.path.abspath(out)}", "file://" + path],
               check=True, capture_output=True)
print("wrote", out, "(raw capture kept in", tmp + ")")
