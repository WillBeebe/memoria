"""Bundle a no-download prediction demo from outputs of bash verify.sh."""
import json
import sys
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED

build = Path("build")
delivery = Path(sys.argv[1])
root = Path((build/"extended-root").read_text().strip())
with ZipFile(delivery/"Memoria.zip", "w", ZIP_DEFLATED) as z:
    z.write(build/"Memory.html","Memory.html")
    z.write(build/"Handoff.html","Handoff.html")
    z.write("runtime/collective.cjs")
    z.write("runtime/precision.cjs")
    z.write("runtime/votes.cjs")
    z.write("runtime/route.cjs")
    z.write("runtime/search.cjs")
    z.write("runtime/frontier.cjs")
    z.write("runtime/trust.cjs")
    z.write("runtime/recent.cjs")
    z.write("runtime/curiosity.cjs")
    z.write("runtime/budget.cjs")
    z.write("runtime/renewal.cjs")
    z.write("runtime/interest.cjs")
    z.write("runtime/rank.cjs")
    z.write("runtime/adapt.cjs")
    z.write("runtime/localtrust.cjs")
    z.write("runtime/links.cjs")
    z.write("runtime/recall.cjs")
    z.write("runtime/attention.cjs")
    z.write(build/"Local.html","Local.html")
    z.write(build/"Efficiency.html","Efficiency.html")
    z.write(build/"Recall.html","Recall.html")
    z.write(build/"Links.html","Links.html")
    z.write(build/"DomainTrust.html","DomainTrust.html")
    z.write(build/"Adaptive.html","Adaptive.html")
    z.write(build/"Targeting.html","Targeting.html")
    z.write(build/"Intrinsic.html","Intrinsic.html")
    z.write(build/"Renewal.html","Renewal.html")
    z.write(build/"Horizon.html","Horizon.html")
    z.write(build/"Budget.html","Budget.html")
    z.write(build/"Curiosity.html","Curiosity.html")
    z.write(build/"Shift.html","Shift.html")
    z.write(build/"Domains.html","Domains.html")
    z.write(build/"Trust.html","Trust.html")
    z.write(build/"Flash.html","Flash.html")
    z.write(build/"Twelve.html","Twelve.html")
    z.write(build/"Retrieve.html","Retrieve.html")
    z.write(build/"Compose.html","Compose.html")
    z.writestr("START.md", """# Shared memory in Fari

Open **Local.html** to see how far a single alert reaches and compare local and global evidence budgets.

Open **Efficiency.html** to compare fixed and adaptive budgets for gathering evidence.

Open **Recall.html** to compare a returning partnership with a stale one.

Open **Links.html** to see domains discover, drop and restore connections.

Open **DomainTrust.html** to compare four domains learning in opposite directions.

Open **Adaptive.html** to compare the response to hidden changes in who improves.

Open **Targeting.html** to explore how quickly the reader finds silent improvements and when accuracy falls.

Open **Intrinsic.html** to compare two learned policies for revisiting neglected contributors.

Open **Renewal.html** to see a Fari reader restart exploration after repeated changes.

Open **Horizon.html** to follow the cost and payoff of early exploration across 10,000 rounds.

Open **Budget.html** to compare the cost of exploration with the chance of finding a better source.

Open **Curiosity.html** to see how a reader rediscovers a source with only one grade per round.

Open **Shift.html** to explore hidden specialty changes, outages, recovery and false redirects.

Open **Domains.html** to compare six topics and see a cold reader choose a source.

Open **Trust.html** to compare learned contributor trust, fixed receipts and peer advice.

Open **Flash.html** to compare the two readers and switch between strict and diagnostic scoring.

Open **Twelve.html** to compare the twelve finalists, their relative support and delayed receipts.

Open **Retrieve.html** to explore two wordings of 128 recorded searches.

Open **Compose.html** to replay two- and three-step routes from separate memories.

Open **Handoff.html** to change teacher support and student temperature on the validation set.

Open **Memory.html** locally. You can select a writer count and switch between rooms that saw the same sequence. The stored Qwen decisions are from the recorded experiment. Reveal the outcome before moving to the next pair.

For a live memory read in a fresh process, use Node 22 or later in the extracted directory.

```sh
node share.cjs predict memory second00 CABBAC --decimals auto
```

Try a different room from second00 to second31. These are read-only snapshots from 4,096 simulated contributors each. They work without downloads. Use a separate directory for writes with your own agents. See README.md for the format and experiments. To rebuild the generated code, install the Fari compiler and point FARIC at it. Regeneration of model outputs is optional and requires the pinned model, which is excluded from this archive.
""")
    for p in Path('.').iterdir():
        if p.is_file() and not p.name.startswith('.'):
            z.write(p)
    for folder in ('results','precision','docs','site','assets','handoff','compose','retrieve','beam','flash','trust','domains','shift','curiosity','budget','renewal','intrinsic','targeting','adaptive','localtrust','links','recall','efficiency','local'):
        for p in Path(folder).rglob('*'):
            if p.is_file() and '__pycache__' not in p.parts:
                z.write(p)
    for key,vs in json.loads((build/"scale/build/tree.json").read_text()).items():
        v = vs["4096"]
        for name in ("current",v+".json"):
            z.write(root/key/name,"memory/"+key+"/"+name)
with ZipFile(delivery/"Memoria.zip") as z:
    assert z.testzip() is None
    print("Archive",len(z.namelist()),"entries")
