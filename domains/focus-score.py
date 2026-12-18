"""Score the single-row diagnostic separately from the primary experiment."""
from collections import Counter
from hashlib import sha256
from pathlib import Path
import json

if not __debug__:
    raise RuntimeError("Enable assertions")
root = Path("build/domains")
source = root/"focus.in"
log = Path("domains/results/focus.jsonl")
assert sha256(source.read_bytes()).hexdigest() == "d3fc88c71eaa596841c6c28a14cecf0edf455bbc9b1056bf0e3115bb74508d78"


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
summary["letters"] = dict(Counter(answers[x["full"]["key"]] for x in load("focus-keys")))
(root/"focus-score.json").write_text(json.dumps(summary, indent=2, sort_keys=True)+"\n")
print("Focused reader", summary)
