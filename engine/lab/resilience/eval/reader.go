package eval

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

// BlindReaderFunc generates a candidate Proof from ONLY the question text and
// retrieved notes (strictly blind to ground-truth answers and source IDs).
type BlindReaderFunc func(ctx context.Context, question string, hits []catalog.Note) (model.Proof, error)

var (
	reYear     = regexp.MustCompile(`\b(1[0-9]{3}|20[0-9]{2})\b`)
	reNumber   = regexp.MustCompile(`\b([0-9]+(?:\.[0-9]+)?)\b`)
	reWeekday  = regexp.MustCompile(`(?i)\b(Mondays?|Tuesdays?|Wednesdays?|Thursdays?|Fridays?|Saturdays?|Sundays?)\b`)
	reMonth    = regexp.MustCompile(`(?i)\b(January|February|March|April|May|June|July|August|September|October|November|December)\b`)
	reTimeWord = regexp.MustCompile(`(?i)\b(noon|midnight|[0-9]{1,2}:[0-9]{2}(?:\s*[ap]\.?m\.?)?|[0-9]{1,2}\s*[ap]\.?m\.?)\b`)
	reCapSeq   = regexp.MustCompile(`\b([A-Z][a-zA-Z'’-]+(?:\s+(?:of|the|and|for|in|at|on|[A-Z][a-zA-Z'’-]+|Nine|Eight|Seven|Six|Five|Four|Three|Two|One|Ten)){0,3})\b`)
	rePrepLoc  = regexp.MustCompile(`\b(?:in|at|from|to|near)\s+(?:the\s+)?([A-Z][a-zA-Z0-9'’-]+(?:\s+(?:[A-Z][a-zA-Z0-9'’-]+|of|the)){0,3})`)
	reByPhrase = regexp.MustCompile(`(?i)\b(?:by\s+(?:replacing|adding|using|removing|tightening|cleaning)|using|with)\s+(?:a|an|the)?\s*([a-z0-9][a-z0-9\s-]{2,28}?)(?:[.,;]|$)`)
)

var stopWords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "can": true, "chose": true, "did": true, "do": true,
	"does": true, "for": true, "from": true, "had": true, "has": true, "have": true,
	"her": true, "his": true, "how": true, "in": true, "into": true, "is": true,
	"it": true, "its": true, "many": true, "meet": true, "meets": true, "much": true,
	"of": true, "on": true, "or": true, "she": true, "that": true, "the": true,
	"their": true, "there": true, "to": true, "was": true, "were": true, "what": true,
	"when": true, "where": true, "which": true, "who": true, "whose": true, "with": true,
}

func tokenizeContent(s string) map[string]bool {
	out := make(map[string]bool)
	cur := strings.Builder{}
	flush := func() {
		if cur.Len() > 0 {
			w := strings.ToLower(cur.String())
			cur.Reset()
			if len(w) >= 3 && !stopWords[w] {
				out[w] = true
			}
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func overlapCount(a, b map[string]bool) int {
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return n
}

func capEntities(s string) []string {
	matches := reCapSeq.FindAllString(s, -1)
	var out []string
	seen := make(map[string]bool)
	for _, m := range matches {
		m = strings.TrimSpace(m)
		if m == "" || stopWords[strings.ToLower(m)] || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func sharedEntity(a, b string) bool {
	ea := capEntities(a)
	if len(ea) == 0 {
		return false
	}
	eb := capEntities(b)
	for _, x := range ea {
		for _, y := range eb {
			if strings.EqualFold(x, y) && len(x) >= 3 {
				return true
			}
		}
	}
	return false
}

type slotKind int

const (
	slotUnknown slotKind = iota
	slotYear
	slotNumber
	slotWeekday
	slotMonth
	slotTime
	slotLocation
	slotPerson
	slotRemedy
	slotCostAbsentCheck
)

func detectSlotKind(q string) slotKind {
	lq := strings.ToLower(q)
	switch {
	case strings.Contains(lq, "how much") || strings.Contains(lq, "cost") || strings.Contains(lq, "charge") || strings.Contains(lq, "price") || strings.Contains(lq, "fee"):
		return slotCostAbsentCheck
	case strings.Contains(lq, "what year") || strings.Contains(lq, "which year"):
		return slotYear
	case strings.Contains(lq, "day of the week") || strings.Contains(lq, "which day") || strings.Contains(lq, "what day"):
		return slotWeekday
	case strings.Contains(lq, "what month") || strings.Contains(lq, "which month"):
		return slotMonth
	case strings.Contains(lq, "what time"):
		return slotTime
	case strings.Contains(lq, "room number") || strings.Contains(lq, "how many") || strings.Contains(lq, "capacity") || strings.Contains(lq, "how long"):
		return slotNumber
	case strings.Contains(lq, "where"):
		return slotLocation
	case strings.Contains(lq, "who"):
		return slotPerson
	case strings.Contains(lq, "what solved") || strings.Contains(lq, "what did") || strings.Contains(lq, "how did"):
		return slotRemedy
	default:
		return slotUnknown
	}
}

func extractSlotSpan(q string, noteText string, kind slotKind) string {
	switch kind {
	case slotCostAbsentCheck:
		if m := regexp.MustCompile(`\$[0-9]+(?:\.[0-9]+)?|\b[0-9]+\s+(?:dollars|pounds|euros|coins|credits)\b`).FindString(noteText); m != "" {
			return strings.TrimSpace(m)
		}
		return ""
	case slotYear:
		return reYear.FindString(noteText)
	case slotWeekday:
		return reWeekday.FindString(noteText)
	case slotMonth:
		return reMonth.FindString(noteText)
	case slotTime:
		return reTimeWord.FindString(noteText)
	case slotNumber:
		qToks := tokenizeContent(q)
		// Avoid returning a year unless asked, or match numeric spans.
		for _, m := range reNumber.FindAllString(noteText, -1) {
			if len(m) == 4 && (strings.HasPrefix(m, "19") || strings.HasPrefix(m, "20")) && !qToks["year"] {
				continue
			}
			return m
		}
		return ""
	case slotLocation:
		if ms := rePrepLoc.FindAllStringSubmatch(noteText, -1); len(ms) > 0 {
			cand := strings.TrimSpace(ms[len(ms)-1][1])
			if !strings.Contains(strings.ToLower(q), strings.ToLower(cand)) {
				return cand
			}
		}
		return ""
	case slotPerson:
		for _, ent := range capEntities(noteText) {
			if !strings.Contains(strings.ToLower(q), strings.ToLower(ent)) && strings.Contains(ent, " ") {
				return ent
			}
		}
		return ""
	case slotRemedy:
		if ms := reByPhrase.FindAllStringSubmatch(noteText, -1); len(ms) > 0 {
			cand := strings.TrimSpace(ms[0][1])
			if strings.Contains(noteText, cand) && !strings.Contains(strings.ToLower(q), strings.ToLower(cand)) {
				return cand
			}
		}
		return ""
	default:
		return ""
	}
}

// BlindProve runs a deterministic, strictly blind reader over (question, hits).
// It never accesses answer keys or ground-truth source IDs, cites only notes
// present in hits, and verifies literal support via model.Proof.Supported.
func BlindProve(_ context.Context, question string, hits []catalog.Note) (model.Proof, error) {
	if len(hits) == 0 || strings.TrimSpace(question) == "" {
		return model.Proof{}, nil
	}
	qToks := tokenizeContent(question)
	kind := detectSlotKind(question)
	if kind == slotUnknown {
		return model.Proof{}, nil
	}

	type scoredNote struct {
		note  catalog.Note
		score int
	}
	scored := make([]scoredNote, len(hits))
	for i, h := range hits {
		scored[i] = scoredNote{
			note:  h,
			score: overlapCount(qToks, tokenizeContent(h.Text)),
		}
	}
	slices.SortStableFunc(scored, func(a, b scoredNote) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.note.ID, b.note.ID)
	})

	// 1. Try 2-hop bridged chain first if top note connects via a shared entity to another hit.
	anchor := scored[0]
	if anchor.score >= 1 {
		for _, partner := range hits {
			if partner.ID == anchor.note.ID {
				continue
			}
			if !sharedEntity(anchor.note.Text, partner.Text) && overlapCount(tokenizeContent(anchor.note.Text), tokenizeContent(partner.Text)) < 2 {
				continue
			}
			if span := extractSlotSpan(question, partner.Text, kind); span != "" {
				p := model.Proof{First: anchor.note.ID, Second: partner.ID, Text: span}
				if ans := p.Supported([]catalog.Note{anchor.note, partner}); ans.Text != "" {
					return p, nil
				}
			}
		}
	}

	// 2. Try direct single-note extraction only when lexical overlap with question is >= 2.
	for _, sn := range scored {
		if sn.score < 2 {
			continue
		}
		if span := extractSlotSpan(question, sn.note.Text, kind); span != "" {
			p := model.Proof{First: sn.note.ID, Text: span}
			if ans := p.Supported([]catalog.Note{sn.note}); ans.Text != "" {
				return p, nil
			}
		}
	}
	return model.Proof{}, nil
}

// VerifyProofSupport validates p against the cited note(s) inside hits using
// model.Proof.Supported without allowing citations outside hits.
func VerifyProofSupport(p model.Proof, hits []catalog.Note) model.Answer {
	if strings.TrimSpace(p.First) == "" || strings.TrimSpace(p.Text) == "" {
		return model.Answer{}
	}
	byID := make(map[string]catalog.Note, len(hits))
	for _, h := range hits {
		byID[h.ID] = h
	}
	var cited []catalog.Note
	n1, ok1 := byID[p.First]
	if !ok1 {
		return model.Answer{}
	}
	cited = append(cited, n1)
	if p.Second != "" {
		n2, ok2 := byID[p.Second]
		if !ok2 || p.Second == p.First {
			return model.Answer{}
		}
		cited = append(cited, n2)
	}
	return p.Supported(cited)
}
