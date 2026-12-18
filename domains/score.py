"""Independently audit sealed choices and join them to held-out signals."""
from collections import Counter
from hashlib import sha256
from itertools import permutations
import json
from pathlib import Path
from random import Random
import sys

if not __debug__:
    raise RuntimeError("Enable assertions")
confirm = "--confirm" in sys.argv
root = Path("build/domains-new" if confirm else "build/domains")
log = Path("domains/results/new" if confirm else "domains/results")/"qwen.jsonl"


def load(name):
    return json.loads((root/(name+".json")).read_bytes())


def sha(path):
    return sha256(path.read_bytes()).hexdigest()


history, requests, held, choices, keys = map(load, ("history", "requests", "held", "choices", "keys"))
topics = list(history[0])
sources = sorted(history[0][topics[0]][0]["reports"])
assert len(history) == 12 and len(topics) == 3 and len(sources) == 4
assert len(requests) == len(held) == len(choices) == len(keys) == 288
assert len({q["question"] for q in requests}) == 288
expected_hash = ("f837df43e5f7803778713c8e2dca01911bea7c14f8728c02546d2673d580c9cb" if confirm else
                 "71ea00c4615c08a78b5188eba9649942fdc8cfb7b08ffe638b6e458ea832cd27")
assert sha(root/"local.in") == expected_hash
answers = {}
for p, line in zip((root/"local.in").read_bytes().splitlines(), log.read_bytes().splitlines(), strict=True):
    key, prompt = json.loads(p)
    digest, length, tokens, raw = json.loads(line)
    assert key == digest == sha256(prompt.encode()).hexdigest() and key not in answers
    assert 0 < length <= 224 and len(tokens) <= 20
    answers[key] = raw.strip()
assert len(answers) == 2016 and set(answers) == {job["id"] for k in keys for job in k.values()}


def count(events, source):
    return sum(event["outcome"] == event["reports"][source] for event in events)


def best(events):
    # All contributors saw the same events. Stable tie break by ID.
    return max(sources, key=lambda source: count(events, source))


for n in (4, 16, 64):
    for world, bank in zip(history, load("banks"+str(n)), strict=True):
        expected = []
        for topic, events in world.items():
            assert len(events) == 64
            for s in sources:
                hits = count(events[:n], s)
                expected.append(["domain."+topic, s, hits, n-hits])
        assert bank["rows"] == sorted(expected)
        encoded = json.dumps([bank["kind"], bank["rows"]], separators=(",", ":")).encode()
        assert bank["digest"] == sha256(encoded).hexdigest()

cases = []
for i, (q, truth, row, job) in enumerate(zip(requests, held, choices, keys)):
    topic = truth["topic"]
    world = history[q["world"]]
    assert set(q) == {"world", "question", "rows", "label", "offset"}
    assert sorted(q["label"]) == sources and set(q["rows"]) == set(topics)
    assert q["world"] == i//24 and q["offset"] in (1, 2)
    assert row["byTopic"] == {t: best(world[t]) for t in topics}
    assert row["global"] == best(sum(world.values(), []))
    direct = {}
    for arm, item in job.items():
        options = q["rows"] if arm == "topic" else q["label"]
        if arm == "renamed":
            options = options[1:]+options[:1]
        assert options == item["options"]
        answer = answers[item["id"]]
        direct[arm] = dict(zip("ABCD", options)).get(answer)
    assert direct == row["choices"]
    predicted = direct.pop("topic")
    assert row["hybrid"] == row["byTopic"].get(predicted)
    votes = truth["reports"]
    picks = dict(direct, hybrid=row["hybrid"], supplied=row["byTopic"][topic],
                 globalBank=row["global"], generalist=truth["generalist"])
    results = {}
    for name, source in picks.items():
        results[name] = (source == truth["specialist"], votes.get(source) == truth["outcome"])
    majority = int(sum(votes.values()) > 2)
    cases.append(dict(world=q["world"], topic=topic, actual=truth["specialist"], guess=predicted,
                      results=results, picks=picks, majority=majority == truth["outcome"],
                      random=sum(v == truth["outcome"] for v in votes.values())/4))

worlds = [[c for c in cases if c["world"] == w] for w in range(12)]
for network in worlds:
    assert len({c["picks"]["generalist"] for c in network}) == 1
    assert len({c["actual"] for c in network} | {network[0]["picks"]["generalist"]}) == 4
for t in topics:
    subset = [c for c in cases if c["topic"] == t]
    assert Counter(c["actual"] for c in subset) == {s: 24 for s in sources}
    for w in range(12):
        positions = [q["label"].index(c["actual"]) for c, q in zip(cases, requests)
                     if c["world"] == w and c["topic"] == t]
        assert Counter(positions) == {i: 2 for i in range(4)}


def score(rows):
    arms = {}
    for arm in rows[0]["picks"]:
        arms[arm] = dict(specialist=sum(c["results"][arm][0] for c in rows),
                         correct=sum(c["results"][arm][1] for c in rows),
                         invalid=sum(c["picks"][arm] is None for c in rows))
    return dict(n=len(rows), arms=arms, topic=sum(c["guess"] == c["topic"] for c in rows),
                vote=sum(c["majority"] for c in rows), random=sum(c["random"] for c in rows),
                sameSource=sum(c["picks"]["full"] == c["picks"]["renamed"] is not None for c in rows))


def contrast(metric):
    def diff(case):
        return case["results"]["full"][metric]-case["results"]["pooled"][metric]
    delta = [sum(map(diff, network)) for network in worlds]
    r = Random(407816)
    bootstrap = sorted(sum(r.choices(delta, k=12)) for _ in range(10000))
    return dict(gained=sum(diff(c) == 1 for c in cases), lost=sum(diff(c) == -1 for c in cases),
                perNetwork=delta, intervalPP=[round(100*bootstrap[i]/len(cases), 2) for i in (249, 9749)])


# Hold Qwen's topic predictions fixed. Permute the row identities in each
# network, preserving all counts and the pairing of its 24 queries.
null = []
for network in worlds:
    scores = []
    for order in permutations(topics):
        remap = dict(zip(topics, order))
        scores.append(sum(c["guess"] is not None and
                          best(history[c["world"]][remap[c["guess"]]]) == c["actual"] for c in network))
    null.append(scores)
r = Random(230469)
samples = sorted(sum(r.choice(row) for row in null) for _ in range(10000))
summary = dict(total=score(cases), domains={t: score([c for c in cases if c["topic"] == t]) for t in topics},
               paired=dict(specialist=contrast(0), correct=contrast(1)),
               hybridPermuted=[samples[i] for i in (249, 4999, 9749)],
               prompts=sha(root/"local.in"), responses=sha(log), sealed=sha(root/"choices.json"),
               letters={a: dict(Counter(answers[j[a]["id"]] for j in keys)) for a in keys[0]})
(root/"score.json").write_text(json.dumps(summary, indent=2, sort_keys=True)+"\n")
print("Cold reader", summary["total"])
