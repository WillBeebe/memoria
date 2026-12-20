package renewal

import (
	"encoding/json"
	"testing"

	"github.com/WillBeebe/memoria/renewal/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	if rule, err := policy.ProbeBudgetRule(policy.MethodKindPeriodic); err != nil || rule != policy.BudgetRulePeriodic251 {
		t.Fatalf("ProbeBudgetRule(Periodic) = (%v, %v), want Periodic251", rule, err)
	}
	if rule, err := policy.ProbeBudgetRule(policy.MethodKindShifted); err != nil || rule != policy.BudgetRuleMatchAlarm {
		t.Fatalf("ProbeBudgetRule(Shifted) = (%v, %v), want MatchAlarm", rule, err)
	}
	if ok, err := policy.MultipleEvents(2); err != nil || !ok {
		t.Fatalf("MultipleEvents(2) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.MultipleEvents(1); err != nil || ok {
		t.Fatalf("MultipleEvents(1) = (%v, %v), want false", ok, err)
	}
	if ok, err := policy.SplitSilent(true, true); err != nil || !ok {
		t.Fatalf("SplitSilent(true, true) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.SplitSilent(false, true); err != nil || ok {
		t.Fatalf("SplitSilent(false, true) = (%v, %v), want false", ok, err)
	}
}

func TestSummarizeEventsAndAuditWindow(t *testing.T) {
	var w auditWindow
	raw := `[3,[1,0,12,80,1,1,0,0,0,0,0,0,0,0,0],[0,1,-1,60,0,0,2,0,0,0,0,0,0,0,0]]`
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		t.Fatalf("unmarshal auditWindow: %v", err)
	}
	if w.Unaffected != 3 || len(w.Topics) != 2 || w.Topics[0][2] != 12 || w.Topics[1][2] != -1 {
		t.Fatalf("unexpected auditWindow: %+v", w)
	}
	ev := summarizeEvents(w.Topics)
	if ev.Topics != 2 || ev.Before != 1 || ev.Early != 1 || ev.Hits128 != 140 || ev.Adopted != 1 {
		t.Fatalf("unexpected EventSummary: %+v", ev)
	}
	if !ev.LagIfDetected.Valid || !ev.LagIfDetected.IsInt || ev.LagIfDetected.IntVal != 12 {
		t.Fatalf("unexpected lag median: %+v", ev.LagIfDetected)
	}
	if ev.ProbesBy32[0] != 1 || ev.ProbesBy32[1] != 2 {
		t.Fatalf("unexpected probesBy32: %+v", ev.ProbesBy32)
	}
}

