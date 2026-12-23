package eval

import (
	"errors"
	"fmt"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
)

// RunContextShrinkage steps slot limits (8..1) and byte recall allowances
// (2048..64) down to the supported-answer failure floor across arms.
func RunContextShrinkage(probes []harness.Question, ids []string, arms map[string]searchFunc, armOrder []string) (ContextShrinkageResults, error) {
	if len(probes) == 0 {
		return ContextShrinkageResults{}, errors.New("shrinkage: empty probes")
	}
	if len(ids) == 0 {
		return ContextShrinkageResults{}, errors.New("shrinkage: empty note ids")
	}
	for _, armName := range armOrder {
		if arms[armName] == nil {
			return ContextShrinkageResults{}, fmt.Errorf("shrinkage: nil search callback for arm %q", armName)
		}
	}

	slotSteps := []int{8, 4, 2, 1}
	byteSteps := []int{2048, 512, 256, 64}
	const floorRate = 0.40

	res := ContextShrinkageResults{
		Schema:               "memoria-resilience-shrinkage-v1",
		PanelID:              "adapt_probes_shrinkage",
		FailureFloorRate:     floorRate,
		SlotSteps:            slotSteps,
		ByteSteps:            byteSteps,
		MinSlotBeforeFailure: slotSteps[0],
		MinByteBeforeFailure: byteSteps[0],
	}

	for _, armName := range armOrder {
		fn := arms[armName]
		for _, slotLimit := range slotSteps {
			cachedHits := make([][]catalog.Note, len(probes))
			for i, q := range probes {
				hits, err := fn(q.Question, ids, slotLimit)
				if err != nil {
					return res, err
				}
				cachedHits[i] = hits
			}
			for _, maxBytes := range byteSteps {
				idx := 0
				boundedSearch := func(_ string, _ []string, _ int) ([]catalog.Note, error) {
					hits := cachedHits[idx]
					idx++
					var kept []catalog.Note
					used := 0
					for _, h := range hits {
						sz := len(h.ID) + len(h.Text)
						if used+sz > maxBytes {
							break
						}
						used += sz
						kept = append(kept, h)
					}
					return kept, nil
				}
				sc, _, err := scorePanel(armName, probes, ids, slotLimit, boundedSearch)
				if err != nil {
					return res, err
				}
				below := sc.CitedExactRate < floorRate
				if below {
					res.FailureFloorReached = true
				} else {
					if slotLimit < res.MinSlotBeforeFailure {
						res.MinSlotBeforeFailure = slotLimit
					}
					if maxBytes < res.MinByteBeforeFailure {
						res.MinByteBeforeFailure = maxBytes
					}
				}
				res.Points = append(res.Points, ShrinkagePoint{
					Arm:            armName,
					SlotLimit:      slotLimit,
					MaxBytes:       maxBytes,
					Evaluated:      sc.Evaluated,
					Recalled:       sc.Recalled,
					JoinsRecalled:  sc.JoinsRecalled,
					CitedExact:     sc.CitedExact,
					CitedExactRate: sc.CitedExactRate,
					BelowFloor:     below,
				})
			}
		}
	}
	return res, nil
}
