"""Independently replay every online prefix and verify the blinded prompts."""
from hashlib import sha256
from pathlib import Path
import json

if not __debug__:
    raise RuntimeError("Enable assertions")
root = Path("build/shift")
logs = Path("shift/results")


def load(key):
    return json.loads((root/(key+".json")).read_bytes())


def sha(p):
    return sha256(p.read_bytes()).hexdigest()


def collect(name, expected):
    path = root/(name+".in")
    assert sha(path) == expected
    prompts = {}
    answers = {}
    for line in path.read_bytes().splitlines():
        key, text = json.loads(line)
        assert sha256(text.encode()).hexdigest() == key and key not in prompts
        prompts[key] = text.split("<|im_start|>user\n")[1].split("<|im_end|>")[0]
    for line in (logs/(name+".jsonl")).read_bytes().splitlines():
        key, length, tokens, answer = json.loads(line)
        assert 0 < length <= 224 and len(tokens) <= 20 and key not in answers
        answers[key] = answer.strip()
    assert list(answers) == list(prompts)
    return prompts, answers


topics = list(json.loads(Path("domains/questions.json").read_text()))
sources = ["s0", "s1", "s2", "s3"]
held, layout, requests, start = map(load, ["held", "layout", "requests", "start"])
assert len(held) == len(layout) == len(requests) == len(start) == 12
topic_text, topic_answer = collect("topic", "c838964d8d3da5e9edcbd721855f8dad5d74c2522557695f41f9495fe833d39b")
pick_text, pick_answer = collect("pick", "e6e643ee30e2cb237897169810af4b7b819d20ed3f111a4bed9a9ca145f2c2b7")


def decode(answers, job):
    return dict(zip("ABCD", job["options"])).get(answers[job["id"]])


def update(history, tick):
    assert len(tick) == 3
    for topic, event in zip(topics, tick):
        assert len(event["reports"]) == 4
        for s, vote in zip(sources, event["reports"]):
            history[topic][s].append(int(vote == event["outcome"]))


def winner(group, n=0):
    return max(sources, key=lambda s: sum(group[s][-n:]))


def audit():
    sealed = load("selections")
    seen = set()
    for i, world in enumerate(held):
        old = [e["best"] for e in world["history"][0]]
        new = [e["best"] for e in world["rotate"][0]]
        assert len(set(old)) == 3 and new == old[1:]+old[:1]
        generalist, = set(sources)-set(old)
        assert len(world["history"]) == 64
        for a, b, c in zip(world["stable"], world["rotate"], world["fail"], strict=True):
            for d in range(3):
                assert a[d]["outcome"] == b[d]["outcome"] == c[d]["outcome"]
                for j, s in enumerate(sources):
                    if s != old[d]:
                        assert a[d]["reports"][j] == c[d]["reports"][j]
                    if s not in (old[d], new[d]):
                        assert a[d]["reports"][j] == b[d]["reports"][j]
        h = {t: {s: [] for s in sources} for t in topics}
        for tick in world["history"]:
            update(h, tick)
        snap = start[i]
        for (scope, s, won, lost), tail in zip(snap["base"]["rows"], snap["tails"], strict=True):
            bits = h[scope.removeprefix("domain.")][s]
            assert (sum(bits), len(bits)) == (won, won+lost)
            assert tail == "".join(map(str, bits[-32:]))
        frozen = guard = {t: winner(h[t]) for t in topics}
        for phase, offset in [("before", 0), ("stable", 8), ("rotate", 8), ("fail", 8), ("recover", 32)]:
            if phase in ("stable", "rotate", "fail"):
                h = {t: {s: v.copy() for s, v in group.items()} for t, group in fork.items()}
                guard = incumbents.copy()
            assert len(world[phase]) == (8 if phase == "before" else 24)
            for j, tick in enumerate(world[phase]):
                t = offset+j
                for d, topic in enumerate(topics):
                    expected = generalist if phase == "fail" else new[d] if phase == "rotate" else old[d]
                    assert tick[d]["best"] == expected
                    row = requests[i][phase][j][d]
                    record = layout[i][d]
                    q = record["questions"][t % 8]
                    order = record["labels"][t]
                    assert sorted(order) == sources
                    if t % 4 == 0:
                        assert all(set(column) == set(sources) for column in zip(*record["labels"][t:t+4]))
                    assert q["q"] in topic_text[q["job"]["id"]]
                    selected = decode(topic_answer, q["job"])
                    assert selected == row["topic"]
                    result = {"supplied": winner(h[topic], 16)}
                    if selected:
                        group = h[selected]
                        result.update(guard=guard[selected], frozen=frozen[selected], all=winner(group))
                        for n in [4, 8, 16, 32]:
                            result["w"+str(n)] = winner(group, n)
                    else:
                        result.update(dict.fromkeys(["guard", "frozen", "all", "w4", "w8", "w16", "w32"]))
                    assert result == row["bank"]
                    for arm, width in [("window", 16), ("lifetime", 64+t)]:
                        job = row[arm]
                        if not selected:
                            assert job is None
                            result[arm] = None
                            continue
                        assert job["options"] == order and len(group["s0"]) == 64+t
                        counts = ", ".join(f"{k}={sum(group[s][-width:])}" for k, s in zip("ABCD", order))
                        text = ("Which forecaster should we consult for this question?\n"+q["q"]+
                                f"\nPast correct predictions out of {width} per forecaster per row:\n"+
                                selected+": "+counts+
                                "\nChoose the forecaster with the best record for the relevant topic. Reply with one letter only: A, B, C or D.")
                        assert text == pick_text[job["id"]]
                        seen.add(job["id"])
                        result[arm] = decode(pick_answer, job)
                    assert result == sealed[i][phase][j][d]
                update(h, tick)
                guard = guard.copy()
                for topic, group in h.items():
                    top = winner(group, 8)
                    if sum(group[top][-8:]) >= sum(group[guard[topic]][-8:])+2:
                        guard[topic] = top
            if phase == "before":
                fork, incumbents = h, guard
                frozen = {t: winner(h[t]) for t in topics}
    assert seen == set(pick_text)
    print("Verified all 3,744 decision prefixes, matched forks and independent record counts.")


if __name__ == "__main__":
    audit()
