"""Measure choices separately from the accuracy of selected forecasts."""
from audit import (audit, held, load, logs, root, sha, sources, topics, topic_answer,
                   layout, decode)
import json


def streak(flags):
    run = 0
    for k, hit in enumerate(flags):
        run = run+1 if hit else 0
        if run == 3:
            return k
    return None


def survival(times):
    obs = sorted(t for t in times if t is not None)
    # Inverse empirical CDF. All censoring occurs at the end of follow-up.
    rank = (len(times)+1)//2
    return dict(n=len(times), reached=len(obs), censored=len(times)-len(obs),
                median=obs[rank-1] if rank and len(obs) >= rank else None,
                by={k: sum(t <= k for t in obs) for k in (8, 12, 16, 23)})


def score(phase, method, picks):
    prior = "fail" if phase == "recover" else "before"
    delays, eligible, leave, sustained_exit = [], [], [], []
    correct = gained = lost = early = late = invalid = missed = 0
    stable_false = stable_any = churn = lost_again = ending = 0
    length = len(held[0][phase])
    curve = [0]*length
    for i, world in enumerate(held):
        for d in range(3):
            events = [tick[d] for tick in world[phase]]
            best = events[0]["best"]
            seq = [tick[d][method] for tick in picks[i][phase]]
            old = world[prior][-1][d]["best"]
            previous = picks[i][prior][-1][d][method]
            right = [s == best for s in seq]
            ending += all(right[-3:])
            lag = streak(right)
            delays.append(lag)
            if previous == old:
                eligible.append(lag)
            if lag is not None and not all(right[lag:]):
                lost_again += 1
            exit_flags = [s is not None and s != old for s in seq]
            leave.append(next((k for k, x in enumerate(exit_flags) if x), None))
            sustained_exit.append(streak(exit_flags))
            stable_any += any(exit_flags)
            stable_false += any(streak(s == x for s in seq) is not None for x in sources if x != best)
            churn += sum(a != b and a is not None and b is not None
                         for a, b in zip([previous]+seq, seq))
            for k, (event, s) in enumerate(zip(events, seq)):
                curve[k] += int(right[k])
                invalid += s is None

                def hit(choice):
                    return choice is not None and event["reports"][sources.index(choice)] == event["outcome"]

                ok = hit(s)
                ref = hit(picks[i][phase][k][d]["lifetime"])
                gained += ok and not ref
                lost += ref and not ok
                correct += ok
                missed += hit(best) and not ok
                if k < 8:
                    early += ok
                if k >= length-8:
                    late += ok
    row = dict(n=length*36, correct=correct, best=sum(curve), invalid=invalid,
               earlyCorrect=early, lateCorrect=late, bestAt=curve, finalThree=ending,
               gained=gained, lost=lost, missedWhenBestCorrect=missed)
    if phase in ("fail", "recover", "rotate"):
        row.update(delay=survival(delays), eligible=survival(eligible),
                   lostAgain=lost_again, firstExit=survival(leave), sustainedExit=survival(sustained_exit))
    if phase == "stable":
        row.update(anyWrong=stable_any, sustainedWrong=stable_false, changes=churn)
    return row


def main():
    audit()
    picks = load("selections")
    methods = list(picks[0]["before"][0][0])
    panel = {}
    for phase in ("before", "stable", "rotate", "fail", "recover"):
        panel[phase] = {m: score(phase, m, picks) for m in methods}
        for m in methods:
            r = panel[phase][m]
            assert r["correct"]-panel[phase]["lifetime"]["correct"] == r["gained"]-r["lost"]
    correct_topics = sum(decode(topic_answer, row["job"]) == topics[d]
                         for network in layout for d, stream in enumerate(network)
                         for row in stream["questions"])
    summary = dict(topicCorrect=correct_topics, phases=panel,
                   sealed=sha(root/"selections.json"), signals=sha(root/"held.json"),
                   snapshots=sha(root/"start.json"),
                   replies={k: sha(logs/(k+".jsonl")) for k in ("topic", "pick")})
    (root/"score.json").write_text(json.dumps(summary, indent=2, sort_keys=True)+"\n")
    print("Method  |  rotation, failure, recovery (median lag, reached, correct)  | stable false redirects")
    for m in methods:
        print(m, *[(r["delay"]["median"], r["delay"]["reached"], r["correct"])
                   for r in [panel[p][m] for p in ("rotate", "fail", "recover")]],
              panel["stable"][m]["sustainedWrong"])


if __name__ == "__main__":
    main()
