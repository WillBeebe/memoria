"""Score the single-row diagnostic separately from the primary experiment."""
from collections import Counter
from hashlib import sha256
from pathlib import Path
import json
import sys

if not __debug__:
    raise RuntimeError("Enable assertions")
confirm = "--confirm" in sys.argv
root = Path("build/domains-new" if confirm else "build/domains")
source = root/"focus.in"
log = Path("domains/results/new" if confirm else "domains/results")/"focus.jsonl"
expected_hash = ("98653c907501d09e4e85c80b9770cb7608d5d0bc3496e62af6bf85aefbaee47f" if confirm else
                 "d3fc88c71eaa596841c6c28a14cecf0edf455bbc9b1056bf0e3115bb74508d78")
assert sha256(source.read_bytes()).hexdigest() == expected_hash


def load(name):
    return json.loads((root/(name+".json")).read_bytes())


answers = {}
for p, line in zip(source.read_bytes().splitlines(), log.read_bytes().splitlines(), strict=True):
    key, text = json.loads(p)
    digest, length, tokens, raw = json.loads(line)
    assert key == digest == sha256(text.encode()).hexdigest()
    assert 0 < length <= 224 and len(tokens) <= 20
    answers[key] = raw.strip()
assert len(answers) == 576
predictions = []
history = load("history")
for job, prior, q in zip(load("focus-keys"), load("choices"), load("requests"), strict=True):
    picks = {}
    for arm in ["full", "renamed"]:
        item = job[arm]
        label = q["label"]
        assert item["options"] == (label if arm == "full" else label[1:]+label[:1])
        picks[arm] = dict(zip("ABCD", item["options"])).get(answers[item["key"]])
    for n, arm in [(4, "four"), (16, "sixteen")]:
        events = history[q["world"]][prior["choices"]["topic"]][:n]
        best = max(sorted(q["label"]), key=lambda s: sum(e["reports"][s] == e["outcome"] for e in events))
        assert best == job[arm]
        picks[arm] = best
    predictions.append(picks)
(root/"focused.json").write_text(json.dumps(predictions)+"\n")
truth = load("held")
summary = {"responses": sha256(log.read_bytes()).hexdigest(),
           "sameSource": sum(p["full"] == p["renamed"] is not None for p in predictions)}
for arm in predictions[0]:
    summary[arm] = dict(specialist=sum(t["specialist"] == p[arm] for p, t in zip(predictions, truth)),
                        correct=sum(t["reports"].get(p[arm]) == t["outcome"] for p, t in zip(predictions, truth)),
                        invalid=sum(p[arm] is None for p in predictions))
from random import Random


def paired(metric):
    delta = []
    for prior, pred, t in zip(load("choices"), predictions, truth, strict=True):
        def hit(s):
            return (s == t["specialist"]) if metric == "specialist" else (t["reports"].get(s) == t["outcome"])
        delta.append(hit(pred["full"])-hit(prior["choices"]["full"]))
    groups = [sum(delta[i:i+24]) for i in range(0, 288, 24)]
    r = Random(407816)
    boot = sorted(sum(r.choices(groups, k=12)) for _ in range(10000))
    return dict(gained=delta.count(1), lost=delta.count(-1), perNetwork=groups,
                intervalPP=[round(boot[i]*100/288, 2) for i in (249, 9749)])


summary["paired"] = {metric: paired(metric) for metric in ["specialist", "correct"]}
summary["letters"] = dict(Counter(answers[x["full"]["key"]] for x in load("focus-keys")))
(root/"focus-score.json").write_text(json.dumps(summary, indent=2, sort_keys=True)+"\n")
print("Focused reader", summary)
