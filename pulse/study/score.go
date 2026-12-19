package study

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"

	"github.com/WillBeebe/memoria/pulse"
)

type Latency struct {
	N, Misses, Within17 int
	Median              float64
	P95                 int
}
type Summary struct {
	Name                                         string
	TasksPerTick, SleepPct, BlockedPct, WrongPct float64
	Cluster, Isolated, Withdrawal                Latency
	Stats                                        pulse.Stats
	FalsePairs, FalseStarts                      int
}
type Paired struct {
	Jobs, Tasks, Timeouts           int64
	Barrier, Independent, SavingPct float64
	SavingCI, IsolatedGapCI         [2]float64
}
type Report struct {
	Networks, Neighborhoods, Horizon int
	Digest                           string
	Arms                             []Summary
	Work, Uniform                    Paired
}

func round(x float64) float64 { return math.Round(x*1e5) / 1e5 }
func med(v []int) float64 {
	slices.Sort(v)
	return float64(v[len(v)/2]+v[(len(v)-1)/2]) / 2
}
func latency(v []int) Latency {
	m := Latency{N: len(v), Median: med(v), P95: v[(95*len(v)-1)/100]}
	for _, x := range v {
		if x < 1 || x > 1000 {
			panic("invalid onset")
		}
		if x <= 17 {
			m.Within17++
		}
		if x == 1000 {
			m.Misses++
		}
	}
	return m
}
func summarize(rows []row, i int) Summary {
	var cluster, solo, withdraw []int
	a := Summary{Name: arms[i].Name}
	var blocked int64
	for _, x := range rows {
		r := x.Runs[i]
		s := r.Stats
		if len(r.Cluster) != 24 || len(r.Isolated) != 3 || len(r.Withdrawal) != 27 {
			panic("cohort mismatch")
		}
		cluster = append(cluster, r.Cluster...)
		solo = append(solo, r.Isolated...)
		withdraw = append(withdraw, r.Withdrawal...)
		a.Stats.Requests += s.Requests
		a.Stats.Tasks += s.Tasks
		a.Stats.Replies += s.Replies
		a.Stats.Alerts += s.Alerts
		a.Stats.Invitations += s.Invitations
		a.Stats.Advanced += s.Advanced
		a.Stats.Expired += s.Expired
		a.Stats.InFlight += s.InFlight
		a.Stats.Peak = max(s.Peak, a.Stats.Peak)
		a.Stats.SleepTicks += s.SleepTicks
		a.Stats.MaxGap = max(s.MaxGap, a.Stats.MaxGap)
		blocked += r.Blocked
		a.FalsePairs += r.FalsePairs
		a.FalseStarts += r.FalseStarts
		a.WrongPct += float64(r.WrongTicks)
	}
	scale := float64(len(rows) * Nodes * Ticks)
	a.TasksPerTick = round(float64(a.Stats.Tasks) / scale)
	a.SleepPct = round(100 * float64(a.Stats.SleepTicks) / scale)
	a.BlockedPct = round(100 * float64(blocked) / scale)
	a.WrongPct = round(100 * a.WrongPct / float64(len(rows)*55*Ticks))
	a.Cluster = latency(cluster)
	a.Isolated = latency(solo)
	a.Withdrawal = latency(withdraw)
	return a
}
func paired(rows []row, uniform bool) Paired {
	a := Paired{Jobs: int64(len(rows) * Nodes * Jobs)}
	for _, x := range rows {
		v := x.Equal
		if uniform {
			v = x.Uniform
		}
		a.Tasks += v.Tasks
		a.Timeouts += v.Timeouts
		a.Independent += float64(v.Independent)
		a.Barrier += float64(v.Barrier)
	}
	a.SavingPct = round(100 * (1 - a.Independent/a.Barrier))
	a.Independent /= float64(len(rows))
	a.Barrier /= float64(len(rows))
	if uniform {
		return a
	}
	rng := rand.New(rand.NewPCG(2027, 320000))
	var gain, gap [4000]float64
	for k := range gain {
		var fast, slow int64
		var adaptive, barrier []int
		for range rows {
			x := rows[rng.IntN(len(rows))]
			fast += x.Equal.Independent
			slow += x.Equal.Barrier
			adaptive = append(adaptive, x.Runs[6].Isolated...)
			barrier = append(barrier, x.Runs[2].Isolated...)
		}
		gain[k] = round(100 * (1 - float64(fast)/float64(slow)))
		gap[k] = med(adaptive) - med(barrier)
	}
	slices.Sort(gain[:])
	slices.Sort(gap[:])
	a.SavingCI = [2]float64{gain[99], gain[3899]}
	a.IsolatedGapCI = [2]float64{gap[99], gap[3899]}
	return a
}
func Score(path, out string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var rows []row
	if err = json.Unmarshal(b, &rows); err != nil {
		return err
	}
	if len(rows) != Seeds {
		return fmt.Errorf("expected %d networks", Seeds)
	}
	r := Report{Networks: Seeds, Neighborhoods: Nodes, Horizon: Ticks, Digest: fmt.Sprintf("%x", sha256.Sum256(b)), Work: paired(rows, false), Uniform: paired(rows, true)}
	for i := range arms {
		r.Arms = append(r.Arms, summarize(rows, i))
	}
	v, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	fmt.Printf("Matched jobs %+v\n", r.Work)
	for _, x := range r.Arms {
		fmt.Printf("%-20s tasks %6.2f  sleep %5.1f%% blocked %5.1f%%  cluster %5g solo %5g p95 %4d misses %3d withdraw %5g false %7.4f%%  gap %d\n", x.Name, x.TasksPerTick, x.SleepPct, x.BlockedPct, x.Cluster.Median, x.Isolated.Median, x.Isolated.P95, x.Isolated.Misses, x.Withdrawal.Median, x.WrongPct, x.Stats.MaxGap)
	}
	return os.WriteFile(out, append(v, '\n'), 0644)
}
