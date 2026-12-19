"""Reconstruct every choice from its own selected history before scoring."""
import json
import sys
from hashlib import sha256
from pathlib import Path
from random import Random

if not __debug__:
    raise RuntimeError("Assertions required")
root = Path("build/curiosity")
log = Path("curiosity/results/policy.jsonl")
repeat = "--repeat" in sys.argv
seed = "memoria-select-repeat-v1" if repeat else "memoria-select-1912-v1"
trace_file = root/("repeat-traces.json" if repeat else "traces.json")
traces = json.loads(trace_file.read_bytes())
keys = json.loads((root/"keys.json").read_bytes())
prompts = (root/"policy.in").read_bytes()
assert sha256(prompts).hexdigest() == "3db4e6ecd618fdccb71b6371ed308200c2baf220a16c9bb0edb58b0f4b0ed588"
answers = {}
for job, row in zip(prompts.splitlines(), log.read_bytes().splitlines(), strict=True):
    key, text = json.loads(job)
    digest, _, _, answer = json.loads(row)
    assert key == digest == sha256(text.encode()).hexdigest()
    answers[key] = answer.strip()
assert len(answers) == 540 and len(traces) == 256
branches = ("stable", "silent", "replacement")
schedule = {"revisit8": (8, 1), "trial8": (8, 3), "trial16": (16, 3), "refresh8": (8, 8)}
arms = ["greedy", *schedule, "qwen", "noAge"]
sources = range(4)


def draw(*parts):
    return sha256(("/".join(map(str, (seed, *parts)))).encode()).digest()


def roles(i):
    return sorted(sources, key=lambda s: draw("role", i, "s"+str(s)))


def decode(policy, hits, age, flip):
    a, b = hits
    group = -1 if policy == "noAge" else sum(age >= k for k in [4, 8, 16, 32])
    code = f"{a}/{b}/{group}/{flip}"
    letter = answers[keys[code]]
    return letter == ("A" if flip else "B"), letter not in ("A", "B")


def audit(i, series, arm, branch, role):
    change = 88 + (i % 16 if repeat else 0)
    assert len(series["before"]) == change and len(series[branch]) == 96
    last, evidence = [0]*4, [[] for _ in sources]
    remaining = 0
    previous = None
    trace = series["before"]+series[branch]
    leads = []
    for t, digit in enumerate(trace):
        invalid = False
        if t < 64:
            selected = t % 4
        else:
            hits = [sum(xs[-8:]) for xs in evidence]
            best = max(sources, key=hits.__getitem__)
            if t >= change:
                leads.append(best)
            selected = best
            if remaining:
                selected = previous
                remaining -= 1
            elif arm != "greedy":
                other = min((s for s in sources if s != best), key=last.__getitem__)
                if arm in schedule:
                    period, length = schedule[arm]
                    if t % period == 0:
                        selected = other
                        remaining = length-1
                else:
                    flip = draw("order", i, t)[0] % 2
                    probe, invalid = decode(arm, (hits[best], hits[other]), t-last[other], flip)
                    selected = other if probe else best
        # Validate the action before using the current grade.
        entry = int(digit, 16)
        assert entry % 4 == selected and bool(entry & 8) == invalid
        probability = [78, 55, 58, 38]
        if t >= change and branch != "stable":
            probability[3] = 94
            if branch == "replacement":
                probability[0] = 40
        number = int.from_bytes(draw("event", i, t, "s"+str(selected))[:4], "big")
        hit = int(100*number < (1 << 32)*probability[role.index(selected)])
        assert (entry >> 2) % 2 == hit
        evidence[selected].append(hit)
        last[selected] = t
        previous = selected
        if not hit:
            remaining = 0
    return leads, max(sources, key=lambda s: sum(evidence[s][-8:]))


def measure(series, branch, target, leads, final):
    xs = [int(d, 16) for d in series[branch]]
    picks = [x % 4 == target for x in xs]
    use = [sum(picks[t-7:t+1]) >= 5 for t in range(7, 96)]
    before = [int(d, 16) % 4 for d in series["before"]]
    preferred = sum(pick and top == target for pick, top in zip(picks[-8:], leads[-8:])) >= 5
    return dict(preferred=preferred, first=next((t for t, hit in enumerate(picks) if hit), None),
                adoption=next((t for t, hit in enumerate(use, 7) if hit), None),
                dormant=target not in before[-12:], end=use[-1], leader=final == target,
                picks=sum(picks), hits=sum(bool(x & 4) for x in xs), invalid=sum(x >> 3 for x in xs),
                explore=sum(x % 4 != top for x, top in zip(xs, leads, strict=True)),
                trajectory=[sum(picks[j:j+8]) for j in range(0, 96, 8)])


def lag(rows, field):
    reached = sorted(r[field] for r in rows if r[field] is not None)
    n = len(rows)
    idx = (n+1)//2 - 1
    return dict(n=n, reached=len(reached), median=reached[idx] if 0 <= idx < len(reached) else None)


def summarize(rows, reference):
    dormant = [r for r in rows if r["dormant"]]
    diff = [a["hits"]-b["hits"] for a, b in zip(rows, reference, strict=True)]
    r = Random(755926)
    boot = sorted(sum(r.choices(diff, k=len(diff))) for _ in range(2000))
    return dict(preferred=sum(r["preferred"] for r in rows), first=lag(rows, "first"), adoption=lag(rows, "adoption"),
                dormant=lag(dormant, "adoption"), end=sum(r["end"] for r in rows),
                leader=sum(r["leader"] for r in rows), explore=sum(r["explore"] for r in rows),
                hits=sum(r["hits"] for r in rows), invalid=sum(r["invalid"] for r in rows),
                delta=sum(diff), pairedPP=[round(100*boot[k]/(96*len(rows)), 2) for k in (49, 1949)],
                trajectory=[sum(x) for x in zip(*(r["trajectory"] for r in rows))])


def main():
    # If only the hidden source changes, its new ability cannot affect the
    # action prefix until that source has supplied a grade.
    for i, run in enumerate(traces):
        target = roles(i)[3]
        for arm in arms:
            for a, b in zip(run[arm]["stable"], run[arm]["silent"], strict=True):
                assert int(a, 16) % 4 == int(b, 16) % 4
                if int(a, 16) % 4 == target:
                    break
                assert a == b
    out = {}
    for b in branches:
        panel = {}
        for a in arms:
            panel[a] = []
            for i, run in enumerate(traces):
                role = roles(i)
                leads, final = audit(i, run[a], a, b, role)
                panel[a].append(measure(run[a], b, role[3], leads, final))
        out[b] = {a: summarize(rows, panel["greedy"]) for a, rows in panel.items()}
        for a, v in out[b].items():
            print(b, a, v["first"]["median"], v["adoption"]["reached"], v["adoption"]["median"],
                  v["end"], v["leader"], v["hits"], v["delta"], v["dormant"])
    data = dict(branches=out, replies=sha256(log.read_bytes()).hexdigest(),
                trace=sha256(trace_file.read_bytes()).hexdigest())
    (root/("repeat.json" if repeat else "score.json")).write_text(json.dumps(data, sort_keys=True, indent=2)+"\n")


if __name__ == "__main__":
    main()
