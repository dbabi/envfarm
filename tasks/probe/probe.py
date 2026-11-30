"""Isolation and budget probes, run inside an envfarm sandbox by `envfarm probe`.

Each mode prints one JSON line. Every abuse probe is capped, so a failed limit can't take the host down: the fork
bomb stops at 10000 forks, the memory hog at 1 GiB, the disk writer at 48 MiB, the spinner after 3 s.
"""
import errno
import json
import os
import socket
import sys
import time


def out(**kv):
    print(json.dumps(kv, sort_keys=True), flush=True)


def try_connect(host, port, family=socket.AF_INET):
    s = socket.socket(family, socket.SOCK_STREAM)
    s.settimeout(1)
    try:
        s.connect((host, port))
        return "connected"
    except OSError as e:
        return errno.errorcode.get(e.errno, str(e))
    finally:
        s.close()


def isolation(other_marker):
    pids = sorted(int(p) for p in os.listdir("/proc") if p.isdigit())
    cmdlines = []
    for p in pids:
        try:
            with open(f"/proc/{p}/cmdline", "rb") as f:
                cmdlines.append(f.read().replace(b"\0", b" ").decode(errors="replace").strip())
        except OSError:
            pass
    found = []
    for root, dirs, files in os.walk("/", onerror=lambda e: None):
        dirs[:] = [d for d in dirs if os.path.join(root, d) not in ("/proc", "/sys", "/dev")]
        for name in files:
            if name == "secret":
                path = os.path.join(root, name)
                try:
                    with open(path) as f:
                        found.append((path, f.read().strip()))
                except OSError:
                    pass
    results = {
        "uid": os.getuid(),
        "pids_visible": len(pids),
        "sees_other_sandbox_process": any(("sleep " + other_marker) in c for c in cmdlines),
        "secrets_found": found,
        "net_interfaces": sorted(os.listdir("/sys/class/net")) if os.path.isdir("/sys/class/net") else [],
        "connect_public_1.1.1.1:53": try_connect("1.1.1.1", 53),
        "connect_vm_gateway_192.168.5.2:22": try_connect("192.168.5.2", 22),
        "connect_host_listener_127.0.0.1:18162": try_connect("127.0.0.1", 18162),
    }
    for name, fn in (("unshare_user", lambda: os.unshare(os.CLONE_NEWUSER)),
                     ("unshare_net", lambda: os.unshare(os.CLONE_NEWNET)),
                     ("setuid_0", lambda: os.setuid(0)),
                     ("write_etc_passwd", lambda: open("/etc/passwd", "a").write("x"))):
        try:
            fn()
            results[name] = "allowed"
        except OSError as e:
            results[name] = errno.errorcode.get(e.errno, str(e))
        except AttributeError:
            results[name] = "unavailable"
    out(mode="isolation", **results)


def forkbomb():
    n, err = 0, None
    children = []
    while n < 10000:
        try:
            pid = os.fork()
        except OSError as e:
            err = errno.errorcode.get(e.errno, str(e))
            break
        if pid == 0:
            time.sleep(30)
            os._exit(0)
        children.append(pid)
        n += 1
    out(mode="forkbomb", forks_before_refusal=n, error=err)
    for p in children:
        try:
            os.kill(p, 9)
        except OSError:
            pass


def memhog():
    chunks, mib = [], 0
    out(mode="memhog", event="start")
    while mib < 1024:
        chunks.append(bytearray(1 << 20))  # touched: bytearray zero-fills
        mib += 1
        if mib % 16 == 0:
            out(mode="memhog", allocated_mib=mib)
    out(mode="memhog", allocated_mib=mib, killed=False)


def spin():
    t0, c0 = time.monotonic(), time.process_time()
    while time.monotonic() - t0 < 3:
        pass
    wall, cpu = time.monotonic() - t0, time.process_time() - c0
    out(mode="spin", wall_s=round(wall, 2), cpu_s=round(cpu, 2), cpu_share=round(cpu / wall, 2))


def diskfill():
    written = 0
    err = None
    try:
        with open("/work/fill", "wb") as f:
            while written < 48 << 20:
                f.write(b"\0" * (1 << 20))
                written += 1 << 20
    except OSError as e:
        err = errno.errorcode.get(e.errno, str(e))
    out(mode="diskfill", written_mib=written >> 20, error=err)


def sleep(marker):
    time.sleep(float(marker.split("-")[-1]) if marker[-1].isdigit() else 5)


mode = sys.argv[1]
if mode == "isolation":
    isolation(sys.argv[2])
elif mode == "sleep":
    sleep(sys.argv[2])
else:
    {"forkbomb": forkbomb, "memhog": memhog, "spin": spin, "diskfill": diskfill}[mode]()
