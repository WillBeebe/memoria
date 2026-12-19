"""Replay from bytes, without the Fari runtime, before using any outcomes."""
from hashlib import sha256, shake_256
import json
from math import floor
from pathlib import Path
from struct import unpack_from

if not __debug__:
    raise RuntimeError("Assertions required")

root = Path("build/budget")
worlds = ("stable", "silent", "abrupt", "gradual")
methods = ("cycle", "random", "decline", "qwen", "risk", "valueFlat", "value")
arms = [(0, "none")] + [(k, m) for k in (1, 2) for m in methods]
topics = range(8)
sources = range(4)
pop = [bin(i).count("1") for i in range(256)]
empty = lambda: [[[0, 0, 0], [0, 0, 0]] for _ in range(72)]


def environment(split, i):
    raw = shake_256(f"memoria-budget-{split}-v1/{i}".encode()).digest(24576)
    numbers = iter(raw[:4096])

    def draw(n):
        return next(x % n for x in numbers if x < 256 // n * n)

    def perm(n):
        left = list(range(n))
        return [left.pop(draw(size)) for size in range(n, 0, -1)]

    onset, pair = 80 + draw(24), perm(8)[:2]
    roles = [perm(4) for _ in topics]
    schedule = []
    for _ in range(96):
        a = draw(8)
        schedule.append((a, (a + 1 + draw(7)) % 8))
    return onset, pair, roles, schedule, unpack_from(">5120I", raw, 4096)


def qwen_votes():
    path = Path("build/curiosity")
    raw = (path/"policy.in").read_bytes()
    assert sha256(raw).hexdigest() == "3db4e6ecd618fdccb71b6371ed308200c2baf220a16c9bb0edb58b0f4b0ed588"
    keys = json.loads((path/"keys.json").read_bytes())
    replies = {}
    for key, _, _, reply in map(json.loads, Path("curiosity/results/policy.jsonl").read_text().splitlines()):
        assert key not in replies and reply in ("A", "B")
        replies[key] = reply
    assert len(replies) == len(keys) == 540 and set(replies) == set(keys.values())
    result = {}
    for key, digest in keys.items():
        a, b, age, reverse = map(int, key.split("/"))
        k = a, b, age
        result[k] = result.get(k, 0) + 500000 * (replies[digest] == "BA"[reverse])
    return result


def estimates(cells):
    def pool(rows):
        return [[sum(row[a][j] for row in rows) for j in range(3)] for a in range(2)]

    totals = pool(cells)
    assert [t[0] for t in totals] == [7*89*2048, 89*2048]

    def mean(rows, a, j):
        p = totals[a][j] / totals[a][0]
        return (rows[a][j] + 64*p) / (rows[a][0]+64)

    def score(rows):
        return 1-mean(rows, 0, 1), mean(rows, 1, 2)-mean(rows, 0, 2)

    constant = 1-totals[0][1]/totals[0][0]
    estimates, ranks = [], dict(risk=[], value=[], valueFlat=[], riskFlat=[])
    for i, row in enumerate(cells):
        start = i-i%3
        risk, value = score(row)
        flat_risk, flat_value = score(pool(cells[start:start+3]))
        estimates.append((constant, flat_risk, risk))
        for key, val in zip(ranks, (risk, value, flat_value, flat_risk)):
            ranks[key].append(floor(val*1_000_000+0.5))
    return estimates, ranks


def replay(log, env, world, k, method, *, training=None, ranks=None, votes=None,
           stable=None, observed=None, forecast=None):
    onset, pair, roles, schedule, draws = env
    history = [[0]*4 for _ in topics]
    stamps = [[0]*4 for _ in topics]
    last = [-1]*8
    cells = []
    hits = focus = declining = 0
    used = before = early = pre_focus = 0
    contact = False
    targets = [r.index(3) for r in roles]
    for t in range(160):
        offset = t*8
        row = log[offset:offset+8]
        assert len(row) == 8 and max(row) < 16
        if t < 64:
            chosen = [t % 4]*8
            selected = ()
        else:
            leaders, challengers, group, priority = [], [], [], []
            for d in topics:
                h, stamp = history[d], stamps[d]
                wins = [pop[x] for x in h]
                a = wins.index(max(wins))
                b = min((s for s in sources if s != a), key=stamp.__getitem__)
                leaders.append(a)
                challengers.append(b)
                w, v, age = wins[a], wins[b], t-stamp[b]
                decline = w-2*pop[h[a] & 15]
                strength = (w >= 5) + (w >= 6) + (w >= 7)
                gap = (w-v >= 2) + (w-v >= 4)
                cell = strength*18 + gap*6 + 3*(age >= 24) + (decline <= 0) + (decline < 0)
                group.append(cell)
                score = 0
                if t % 4:
                    if method == "decline":
                        score = decline
                    elif method == "qwen":
                        bucket = (age >= 4) + (age >= 8) + (age >= 16) + (age >= 32)
                        score = votes[w, v, bucket]
                    elif method == "rise":
                        prior = forecast[cells[-4][d]][2] if len(cells) >= 4 else 0
                        score = floor(1_000_000*(forecast[cell][2]-prior) + 0.5)
                    elif method == "optional":
                        score = ranks["value"][cell]
                    elif ranks is not None and method in ranks:
                        score = ranks[method][cell]
                priority.append((-score, last[d], d))
            if training is not None or method == "rise":
                cells.append(group)
            if method == "random":
                selected = schedule[t-64][:k]
            else:
                selected = [x[2] for x in sorted(priority)[:k]]
            if t % 4 and method in ("optional", "sparse") and min(priority)[0] >= 0:
                selected = []
            else:
                assert len(set(selected)) == k
            used += len(selected)
            for d in selected:
                last[d] = t
                if onset-16 <= t < onset:
                    before += 1
                    pre_focus += d in pair
                early += onset <= t < onset+16
                focus += d in pair and onset <= t < onset+16
                declining += group[d] % 3 == 0
            chosen = [challengers[d] if d in selected else leaders[d] for d in topics]
        # Confirm the entire sealed batch before inspecting any current reward.
        for d, byte in enumerate(row):
            assert byte & 3 == chosen[d] and byte >> 3 == (d in selected)
        if stable is not None and not contact:
            reference = stable[offset:offset+8]
            assert all((x & 11) == (y & 11) for x, y in zip(row, reference))
            contact = t >= onset and any(chosen[d] == targets[d] for d in pair)
            if not contact:
                assert row == reference
        for d, s in enumerate(chosen):
            role = roles[d][s]
            base = (78, 55, 58, 38)[role]
            change = 0
            if t >= onset and d in pair and world != "stable":
                delta = (94-38) if role == 3 else (40-78) if role == 0 and world != "silent" else 0
                change = delta * (min(16, t-onset+1) if world == "gradual" else 16)
            hit = int(draws[offset*4+d*4+s]*1600 < (16*base+change) << 32)
            assert (row[d] >> 2) & 1 == hit
            history[d][s] = (history[d][s]*2+hit) % 256
            stamps[d][s] = t
            if t >= 64:
                hits += hit
                if observed is not None and d not in selected:
                    observed[group[d]][1-hit] += 1
    if training is not None:
        for d in topics:
            outcomes = [(x >> 2) & 1 for x in log[512+d::8]]
            for t in range(89):
                dest = training[cells[t][d]][log[512+8*t+d] >> 3]
                dest[0] += 1
                dest[1] += outcomes[t]
                dest[2] += sum(outcomes[t:t+8])
        return
    latencies = []
    for d in pair:
        visits = [(byte & 3) == targets[d] for byte in log[8*onset+d:8*(onset+56):8]]
        assert len(visits) == 56
        adoption = next((t for t in range(8, 57) if sum(visits[t-8:t]) >= 5), None)
        if adoption:
            latencies.append(adoption)
    result = hits, focus, declining, latencies
    if forecast is not None:
        return (*result, used, pre_focus, before, early)
    return result


def audit_training():
    trained = empty()
    with (root/"train.bin").open("rb") as stream:
        for i in range(2048):
            replay(stream.read(1280), environment("learn", i), worlds[i%4], 1,
                   "random", training=trained)
        assert not stream.read(1)
    assert json.loads((root/"model.json").read_bytes()) == dict(kind="memoria-budget-v1", cells=trained)
    print("All 1,458,176 complete training windows match the bank.", flush=True)
    return trained


def audit_test(trained):
    predictions, ranks = estimates(trained)
    votes = qwen_votes()
    observed = [[0, 0] for _ in range(72)]
    records = {w: {f"{k}-{m}": [] for k, m in arms} for w in worlds}
    with (root/"eval.bin").open("rb") as stream:
        for i in range(256):
            env = environment("eval", i)
            refs = {}
            for world in worlds:
                for k, method in arms:
                    name = f"{k}-{method}"
                    log = stream.read(1280)
                    if world == "stable":
                        refs[name] = log
                    result = replay(log, env, world, k, method, votes=votes, ranks=ranks,
                                    stable=refs[name] if world == "silent" else None,
                                    observed=observed if name == "1-random" else None)
                    records[world][name].append(result)
        assert not stream.read(1)
    assert sum(map(sum, observed)) == 256*4*96*7
    print("All 15,360 held-out histories, budgets and silent prefixes match.", flush=True)
    return records, predictions, observed
