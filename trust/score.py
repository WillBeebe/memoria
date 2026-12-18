"""Audit the frozen policy and score the sealed paths in a separate process."""
from hashlib import sha256
import json
from pathlib import Path

if not __debug__:
    raise RuntimeError("Assertions are required")


def load(name):
    return json.loads(Path("build", name + ".json").read_text())


def data(name):
    return load("trust/" + name)


graph = load("beam/index")["graph"]
axes = load("beam/index")["axes"]
cards = load("retrieve/library")["cards"]
past = load("beam/queries")
used = set()
for name in ("targets", "extra-targets", "fresh-targets", "last-targets"):
    used.update(i for row in load("retrieve/" + name) for i in row)
names = [[a[(i >> (8 - 4*j)) & 15] for j, a in enumerate(axes)] for i in range(4096)]
original = {w: c for card in cards for ref in card["refs"] for w, c in zip(ref["names"], ref["clues"])}
alternate = json.loads(Path("retrieve/paraphrase.json").read_text())
descriptions = [[[table[w] for w in key] for table in (original, alternate)] for key in names]
targets = {"previous": load("beam/targets")}
for split in ("previous", "history", "tune", "test"):
    if split != "previous":
        targets[split] = data(split + "-targets")
    panel, paths = data(split), targets[split]
    assert len(panel) == len(paths) == 128
    for i, (q, path) in enumerate(zip(panel, paths)):
        assert len(path) == 3 and q["description"] == descriptions[path[0]]
        assert q["goal"] == past[i % 2]["goal"]
        assert len(q["reports"]) == 3
        assert all(len(row) == 3 and all(0 <= z < 8 for z in row) for row in q["reports"])
        if split == "previous":
            assert q["reports"][0] == past[i]["hints"]
        for a, b in zip(path, path[1:]):
            ref, = [r for r in cards[a]["refs"] if r["relation"].startswith(("received", "sent")[i % 2])]
            assert names[b] == ref["names"]
        if i % 2:
            group = set(path + paths[i-1])
            assert len(group) == 5 and path[0] == paths[i-1][0] and group.isdisjoint(used)
            used.update(group)

ledger = data("ledger")
compact = json.dumps([ledger["kind"], ledger["rows"]], separators=(",", ":"))
assert sha256(compact.encode()).hexdigest() == ledger["digest"]
counts = {(s, k): (w, l) for s, k, w, l in ledger["rows"]}
assert len(counts) == len(ledger["rows"]) == 21
lane_rates = {}
for i, source in enumerate(("north", "west", "east")):
    wins = sum(graph[x]["lane"] == z for q, path in zip(data("history"), targets["history"])
               for x, z in zip(path, q["reports"][i]))
    assert counts["lanes", source] == (wins, 384-wins)
    lane_rates[source] = round((wins+1)/392, 6)

known, unseen = data("known"), data("unseen")
assert known | unseen == {v: k for table in [original, alternate] for k, v in table.items()}
assert set(known.values()).isdisjoint(unseen.values())
assert all(len(set(a) & set(known.values())) == 8 for a in axes)
assert data("availability") == sorted(unseen)
readers = ("qwen", "deepseek")
sealed = data("paths")
trials = data("trials")
ranked = {}
for r in readers:
    raw = Path("flash/results", r+".jsonl").read_text().splitlines()
    ranked[r] = {job["key"]: [t.strip() for t in json.loads(line)[3].strip().lower().removesuffix(".").split(",")[:3]]
                 for job, line in zip(load("flash/keys"), raw, strict=True) if job["kind"] == "rank"}

policy, terms = {}, {}
for r, other in zip(readers, reversed(readers)):
    def top(reader, cue):
        return ranked[reader][cue][0]

    wins = sum(top(other, c) == w != top(r, c) for c, w in known.items())
    losses = sum(top(r, c) == w != top(other, c) for c, w in known.items())
    assert counts["term."+r, other] == (wins, losses)
    allow = wins >= max(3, 2*losses)
    policy[r] = {"preferPeer": allow}
    terms[r] = {}
    for mode, table in sealed["votes"][r].items():
        for c in known | unseen:
            consult = mode == "unconditional" or (allow and (mode == "shared" or mode == "half" and c in unseen))
            vote = top(other, c)
            assert table[c] == (vote if consult and vote in ranked[r][c] else top(r, c))
        terms[r][mode] = dict(correct=sum(table[c] == w for c, w in unseen.items()),
                              changed=sum(table[c] != top(r, c) for c in unseen))
    for group in ("one", "three"):
        scope = "path."+r+"."+group
        scores = []
        for n in range(4):
            level = "level"+str(n)
            hits = sum(a == b for a, b in zip(trials[scope+"."+level], targets["tune"]*2, strict=True))
            assert counts[scope, level] == (hits, 256-hits)
            scores.append(hits)
        policy[r][group] = [0, .25, .5, 1][scores.index(max(scores))]


def joint(path, target, routes):
    total = 0
    for start in range(3):
        x, expected = start, []
        for i in target:
            x = (x+cards[i]["turn"]) % 3
            expected.append(x)
        key = ",".join(map(str, [cards[i]["turn"] for i in path]+[start]))
        total += path == target and routes[key] == expected
    return total


def delta(hits, baseline):
    return [sum(h and not b for h, b in zip(hits, baseline)), sum(b and not h for h, b in zip(hits, baseline))]


out = {}
for key, results in sealed["paths"].items():
    split, wording, r = key.split(".")
    d = ("original", "reworded").index(wording)
    other = readers[1-readers.index(r)]
    expected = targets[split]
    archive = load("flash/"+r+"-extended")
    if split == "previous":
        for mode, old in (("alone", "blank"), ("fixed", "twelve")):
            assert results[mode] == [row["path"] for row in archive["panels"][wording][old]]
    for group in ("one", "three"):
        if policy[r][group] == 0:
            assert results[group] == results["alone"]
    if not policy[r]["preferPeer"]:
        assert results["shared"] == results["half"] == results["alone"]
    modes = {**results, "peerOnly": sealed["paths"][".".join([split, wording, other])]["alone"]}
    exact = {m: [p == t for p, t in zip(v, expected, strict=True)] for m, v in modes.items()}
    scores = {}
    for mode, paths in modes.items():
        reader = other if mode == "peerOnly" else r
        routes = archive["routes"] if reader == r else load("flash/"+other+"-extended")["routes"]
        for i, path in enumerate(paths):
            cues = descriptions[expected[i][0]][d]
            for idx in path:
                assert all(word in ranked[reader][cue] for word, cue in zip(names[idx], cues))
                ref, = [v for v in graph[idx]["refs"] if v["relation"].startswith(("received", "sent")[i % 2])]
                cues = ref["description"][d]
        hits = exact[mode]
        scores[mode] = dict(exact=sum(hits), pairs=sum(a and b for a, b in zip(hits[::2], hits[1::2])),
                            joint=sum(joint(p, t, routes) for p, t in zip(paths, expected)),
                            vsFixed=delta(hits, exact["fixed"]), vsAlone=delta(hits, exact["alone"]))
    out[key] = scores
assert len(out) == 8
summary = dict(ledger=ledger["digest"], sealed=sha256(Path("build/trust/paths.json").read_bytes()).hexdigest(),
               lanes=lane_rates, policy=policy, unseen=terms, panels=out)
Path("build/trust/score.json").write_text(json.dumps(summary, sort_keys=True, indent=2)+"\n")
for r in readers:
    v = out["test.reworded."+r]
    print(r, {k: x["exact"] for k, x in v.items()}, "of 128")
