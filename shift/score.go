package shift

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/WillBeebe/memoria/shift/internal/policy"
)

type SurvivalBy struct {
	K8  int `json:"8"`
	K12 int `json:"12"`
	K16 int `json:"16"`
	K23 int `json:"23"`
}

type Survival struct {
	By       SurvivalBy `json:"by"`
	Censored int        `json:"censored"`
	Median   *int       `json:"median"`
	N        int        `json:"n"`
	Reached  int        `json:"reached"`
}

func streak(flags []bool) *int {
	run := 0
	for k, hit := range flags {
		if hit {
			run++
		} else {
			run = 0
		}
		reached, err := policy.ReachedStreak(uint64(run))
		if err == nil && reached {
			v := k
			return &v
		}
	}
	return nil
}

func survival(times []*int) Survival {
	var obs []int
	for _, t := range times {
		if t != nil {
			obs = append(obs, *t)
		}
	}
	sort.Ints(obs)
	rank := (len(times) + 1) / 2
	var med *int
	if rank > 0 && len(obs) >= rank {
		v := obs[rank-1]
		med = &v
	}
	countLE := func(limit int) int {
		c := 0
		for _, t := range obs {
			if t <= limit {
				c++
			}
		}
		return c
	}
	return Survival{
		By: SurvivalBy{
			K8:  countLE(8),
			K12: countLE(12),
			K16: countLE(16),
			K23: countLE(23),
		},
		Censored: len(times) - len(obs),
		Median:   med,
		N:        len(times),
		Reached:  len(obs),
	}
}

func scorePhase(held []World, phase, method string, picks []SelectionWorld) (map[string]any, error) {
	ph := parsePhase(phase)
	priorIsFail, err := policy.PriorIsFail(ph)
	if err != nil {
		return nil, err
	}
	prior := "before"
	if priorIsFail {
		prior = "fail"
	}
	var delays, eligible, leave, sustainedExit []*int
	var correct, gained, lost, early, late, invalid, missed int
	var stableFalse, stableAny, churn, lostAgain, ending int
	length := len(held[0].PhaseEvents(phase))
	curve := make([]int, length)

	for i, world := range held {
		phaseEvents := world.PhaseEvents(phase)
		priorEvents := world.PhaseEvents(prior)
		for d := 0; d < 3; d++ {
			events := make([]Event, length)
			for k := 0; k < length; k++ {
				events[k] = phaseEvents[k][d]
			}
			best := events[0].Best
			seq := make([]*string, length)
			for k := 0; k < length; k++ {
				seq[k] = picks[i][phase][k][d][method]
			}
			oldBest := priorEvents[len(priorEvents)-1][d].Best
			priorPicks := picks[i][prior]
			previous := priorPicks[len(priorPicks)-1][d][method]

			right := make([]bool, length)
			for k, s := range seq {
				right[k] = s != nil && *s == best
			}
			if length >= 3 && right[length-3] && right[length-2] && right[length-1] {
				ending++
			}
			lag := streak(right)
			delays = append(delays, lag)
			if previous != nil && *previous == oldBest {
				eligible = append(eligible, lag)
			}
			if lag != nil {
				allAfter := true
				for k := *lag; k < length; k++ {
					if !right[k] {
						allAfter = false
						break
					}
				}
				if !allAfter {
					lostAgain++
				}
			}
			exitFlags := make([]bool, length)
			var firstLeave *int
			anyExit := false
			for k, s := range seq {
				if s != nil && *s != oldBest {
					exitFlags[k] = true
					anyExit = true
					if firstLeave == nil {
						v := k
						firstLeave = &v
					}
				}
			}
			leave = append(leave, firstLeave)
			sustainedExit = append(sustainedExit, streak(exitFlags))
			if anyExit {
				stableAny++
			}
			falseRedirect := false
			for _, x := range Sources {
				if x == best {
					continue
				}
				xFlags := make([]bool, length)
				for k, s := range seq {
					xFlags[k] = s != nil && *s == x
				}
				if streak(xFlags) != nil {
					falseRedirect = true
					break
				}
			}
			if falseRedirect {
				stableFalse++
			}
			for k := 0; k < length; k++ {
				var a *string
				if k == 0 {
					a = previous
				} else {
					a = seq[k-1]
				}
				b := seq[k]
				if a != nil && b != nil && *a != *b {
					churn++
				}
			}
			for k := 0; k < length; k++ {
				if right[k] {
					curve[k]++
				}
				s := seq[k]
				if s == nil {
					invalid++
				}
				hit := func(choice *string) bool {
					if choice == nil {
						return false
					}
					idx := slices.Index(Sources, *choice)
					if idx < 0 {
						return false
					}
					return events[k].Reports[idx] == events[k].Outcome
				}
				ok := hit(s)
				ref := hit(picks[i][phase][k][d]["lifetime"])
				if ok && !ref {
					gained++
				}
				if ref && !ok {
					lost++
				}
				if ok {
					correct++
				}
				if hit(&best) && !ok {
					missed++
				}
				if k < 8 && ok {
					early++
				}
				if k >= length-8 && ok {
					late++
				}
			}
		}
	}

	bestSum := 0
	for _, c := range curve {
		bestSum += c
	}
	row := map[string]any{
		"n":                     length * 36,
		"correct":               correct,
		"best":                  bestSum,
		"invalid":               invalid,
		"earlyCorrect":          early,
		"lateCorrect":           late,
		"bestAt":                curve,
		"finalThree":            ending,
		"gained":                gained,
		"lost":                  lost,
		"missedWhenBestCorrect": missed,
	}
	hasTrans, err := policy.HasTransitionMetrics(ph)
	if err != nil {
		return nil, err
	}
	if hasTrans {
		row["delay"] = survival(delays)
		row["eligible"] = survival(eligible)
		row["lostAgain"] = lostAgain
		row["firstExit"] = survival(leave)
		row["sustainedExit"] = survival(sustainedExit)
	}
	if phase == "stable" {
		row["anyWrong"] = stableAny
		row["sustainedWrong"] = stableFalse
		row["changes"] = churn
	}
	return row, nil
}

func RunScore(root, logs, questionsPath string) (map[string]any, []byte, error) {
	ctx, err := LoadContext(root, logs, questionsPath)
	if err != nil {
		return nil, nil, err
	}
	picks, err := ctx.Audit()
	if err != nil {
		return nil, nil, err
	}
	fmt.Println("Verified all 3,744 decision prefixes, matched forks and independent record counts.")

	methods := make([]string, 0, len(picks[0]["before"][0][0]))
	for m := range picks[0]["before"][0][0] {
		methods = append(methods, m)
	}
	sort.Strings(methods)

	phases := []string{"before", "stable", "rotate", "fail", "recover"}
	panel := make(map[string]map[string]map[string]any, len(phases))
	for _, phase := range phases {
		panel[phase] = make(map[string]map[string]any, len(methods))
		for _, m := range methods {
			r, err := scorePhase(ctx.Held, phase, m, picks)
			if err != nil {
				return nil, nil, err
			}
			panel[phase][m] = r
		}
		lifetimeCorrect := panel[phase]["lifetime"]["correct"].(int)
		for _, m := range methods {
			r := panel[phase][m]
			if r["correct"].(int)-lifetimeCorrect != r["gained"].(int)-r["lost"].(int) {
				return nil, nil, fmt.Errorf("phase %s method %s: gained-lost identity failed", phase, m)
			}
		}
	}

	correctTopics := 0
	for _, network := range ctx.Layout {
		for d, stream := range network {
			for _, row := range stream.Questions {
				dec := Decode(ctx.TopicAnswer, row.Job)
				if dec != nil && *dec == ctx.Topics[d] {
					correctTopics++
				}
			}
		}
	}

	sealedSHA, err := FileSHA256(filepath.Join(root, "selections.json"))
	if err != nil {
		return nil, nil, err
	}
	signalsSHA, err := FileSHA256(filepath.Join(root, "held.json"))
	if err != nil {
		return nil, nil, err
	}
	snapshotsSHA, err := FileSHA256(filepath.Join(root, "start.json"))
	if err != nil {
		return nil, nil, err
	}
	topicSHA, err := FileSHA256(filepath.Join(logs, "topic.jsonl"))
	if err != nil {
		return nil, nil, err
	}
	pickSHA, err := FileSHA256(filepath.Join(logs, "pick.jsonl"))
	if err != nil {
		return nil, nil, err
	}

	summary := map[string]any{
		"topicCorrect": correctTopics,
		"phases":       panel,
		"sealed":       sealedSHA,
		"signals":      signalsSHA,
		"snapshots":    snapshotsSHA,
		"replies": map[string]string{
			"topic": topicSHA,
			"pick":  pickSHA,
		},
	}
	out, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	out = append(out, '\n')
	if err := os.WriteFile(filepath.Join(root, "score.json"), out, 0o644); err != nil {
		return nil, nil, err
	}
	return summary, out, nil
}
