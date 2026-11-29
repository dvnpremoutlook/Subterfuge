"""Client for cmd/tidegym: a Tidebound RL environment over JSON lines.

    env = TideEnv()                      # builds and starts ../cmd/tidegym
    obs = env.reset(seed=1, seats=["greedy", "greedy-aggro", "dip-opportunist"])
    while not obs["done"]:
        obs = env.step(len(obs["cands"]) - 1)   # last candidate = launch nothing
    print(obs["reward"])

Each observation's "cands" is a list of feature vectors (see env.features),
one per candidate attack proposed by the tuned policy, plus a final no-op.
"""
import json
import os
import subprocess

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


class TideEnv:
    def __init__(self, archive=None, binary=None):
        if binary is None:
            binary = os.path.join(ROOT, "tidegym.bin")
            subprocess.run(["go", "build", "-o", binary, "./cmd/tidegym"], cwd=ROOT, check=True)
        args = [binary] + (["-archive", archive] if archive else [])
        self.proc = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1)
        self.features = self._call({"cmd": "info"})["features"]

    def _call(self, msg):
        self.proc.stdin.write(json.dumps(msg) + "\n")
        self.proc.stdin.flush()
        line = self.proc.stdout.readline()
        if not line:
            raise RuntimeError("tidegym exited")
        out = json.loads(line)
        if out.get("error"):
            raise RuntimeError(out["error"])
        return out

    def reset(self, seed, seats=None, learner_seat=-1):
        msg = {"cmd": "reset", "seed": int(seed), "learner_seat": learner_seat}
        if seats:
            msg["seats"] = list(seats)
        return self._call(msg)

    def step(self, action):
        return self._call({"cmd": "step", "action": int(action)})

    def close(self):
        try:
            self._call_noreply({"cmd": "close"})
        finally:
            self.proc.wait(timeout=10)

    def _call_noreply(self, msg):
        self.proc.stdin.write(json.dumps(msg) + "\n")
        self.proc.stdin.flush()
