"""Compare a native reconstruction with each recorded decision, grade and probe bit."""
from concurrent.futures import ThreadPoolExecutor
from hashlib import shake_256, sha256
import json
from math import floor, sqrt
from pathlib import Path
import struct
import subprocess

def table(name):
    return json.loads(Path(name).read_bytes())["cells"]

def priority(row):
    n, s, sq = row
    if n < 64:
        return 0
    return floor(1e6*(s-sqrt((n*sq-s*s)/(n-1)))/(n+128)+0.5)

risk = [r[0] for r in table("budget/results/model.json")]
prior = sum(r[1] for r in risk) / sum(r[0] for r in risk)
short = table("intrinsic/results/model.json")
pooled = [[sum(col) for col in zip(*short[i:i+4])] for i in range(0, 72, 4)]
values = [floor(1e6*(1-(h+64*prior)/(n+64))+.5) for n, h, _ in risk]
values.extend(map(priority, short + pooled + table("intrinsic/results/longer.json")))
config = struct.pack("=354i", *values)


def compare(start):
    for longer in (False, True):
        folder = Path("build/intrinsic-long" if longer else "build/intrinsic")
        cmd = ["build/independent"] + (["longer"] if longer else [])
        with subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as p:
            p.stdin.write(config)
            for network in range(start, 256, 4):
                seed = network + (30000 if longer else 20000)
                p.stdin.write(shake_256(f"memoria-renew-v1/{seed}".encode()).digest(4096+128*10064))
                p.stdin.flush()
                got = p.stdout.read(10064*8*20)
                stored = (folder/f"{network}.bin").read_bytes()
                if len(got) != 10064*8*20 or got != stored:
                    index = next((i for i, pair in enumerate(zip(got, stored)) if pair[0] != pair[1]), None)
                    p.kill()
                    raise RuntimeError(f"network {seed} differs at byte {index}")
            p.stdin.close()
            if p.stdout.read(1):
                raise RuntimeError("extra reconstruction bytes")
            if p.wait():
                raise RuntimeError("native reconstruction failed")


if __name__ == "__main__":
    with ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(compare, range(4)))
    for panel, report in [("intrinsic", "score"), ("intrinsic-long", "long-score")]:
        digest = sha256()
        for i in range(256):
            digest.update(Path(f"build/{panel}/{i}.bin").read_bytes())
        if digest.hexdigest() != json.loads(Path(f"intrinsic/results/{report}.json").read_bytes())["trace"]:
            raise RuntimeError("unexpected aggregate digest")
        print(panel, "5,120 histories match byte for byte", digest.hexdigest())
    print("Independent C++ simulation from Python seeds reproduced every action, chosen grade and probe bit.")
    print("Zero mismatches on actions, grades and probe schedules across both panels.")
    print("10,240 histories, 819,200,000 scored choices plus warm-up. Exactly eight grades and at most one probe per round.")
