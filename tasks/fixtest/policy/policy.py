"""Scripted policy for the fixtest task.

Loop: run the visible tests; if they fail, ask the model (over the Unix socket at EF_MODEL_SOCK, the episode's only
way out) for a patch and apply it. Every action is one JSON line on stdout: that is the trajectory envfarm digests.
Nothing here reads the clock, sets a wall-clock timeout or uses unseeded randomness, and test output is stripped of
timings, so the same seed and the same model answers give byte-identical trajectories.
"""
import http.client
import json
import os
import random
import re
import socket
import subprocess
import sys

REPO = "/work/repo"


class UnixHTTPConnection(http.client.HTTPConnection):
    # No wall-clock limit of its own: envfarm budgets the episode in CPU time, and a wall-clock timeout here would
    # make the trajectory depend on how loaded the host is.
    def __init__(self, path, timeout=None):
        super().__init__("model", timeout=timeout)
        self.unix_path = path

    def connect(self):
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        s.connect(self.unix_path)
        self.sock = s


def log(**kv):
    sys.stdout.write(json.dumps(kv, sort_keys=True) + "\n")
    sys.stdout.flush()


def run_tests():
    p = subprocess.run([sys.executable, "-m", "unittest", "-q", "test_stats"], cwd=REPO,
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    out = re.sub(r"Ran (\d+) tests? in [0-9.]+s", r"Ran \1 tests", p.stdout)
    return p.returncode, out


def ask(sock, req):
    c = UnixHTTPConnection(sock)
    try:
        c.request("POST", "/v1/complete", body=json.dumps(req, sort_keys=True),
                  headers={"Content-Type": "application/json"})
        r = c.getresponse()
        body = r.read().decode()
        return r.status, body
    finally:
        c.close()


def apply(patch):
    path = os.path.join(REPO, os.path.basename(patch["path"]))
    with open(path) as f:
        src = f.read()
    if patch["find"] not in src:
        return False
    with open(path, "w") as f:
        f.write(src.replace(patch["find"], patch["replace"], 1))
    return True


def main():
    seed = int(os.environ["EF_SEED"])
    max_steps = int(os.environ.get("EF_MAX_STEPS", "4"))
    sock = os.environ["EF_MODEL_SOCK"]
    rng = random.Random(seed)
    # The policy's own choice, driven by the seed: how much failure output to send the model.
    context = rng.choice([400, 800, 1600])
    log(event="start", seed=seed, context=context)
    rc = 1
    for step in range(max_steps):
        rc, out = run_tests()
        log(event="test", step=step, rc=rc, tail=out.strip().splitlines()[-1:])
        if rc == 0:
            break
        with open(os.path.join(REPO, "stats.py")) as f:
            src = f.read()
        status, body = ask(sock, {"seed": seed, "step": step, "file": "stats.py", "source": src,
                                  "failure": out[-context:]})
        if status != 200:
            log(event="model-error", step=step, status=status)
            break
        resp = json.loads(body)
        ok = apply(resp["patch"])
        log(event="patch", step=step, id=resp["id"], created=resp["created"], patch=resp["patch"]["id"], applied=ok)
    else:
        rc, out = run_tests()
        log(event="test", step=max_steps, rc=rc, tail=out.strip().splitlines()[-1:])
    log(event="done", passed=rc == 0)


main()
