package shelf

import (
	"strings"
	"unicode"
)

// Integer reads an unsigned value of up to nine digits. Source words can
// include surrounding punctuation, ordinal suffixes and grouped thousands.
// A sign, fraction or second number invalidates the observation.
func Integer(word string) (int, bool) {
	word = strings.TrimLeft(word, "([{\"'“‘$£")
	word = strings.TrimRight(word, ")]}\"'”’.,:;!?")
	if len(word) >= 3 {
		switch word[len(word)-2:] {
		case "st", "nd", "rd", "th":
			word = word[:len(word)-2]
		}
	}
	n, digits, group := 0, 0, 0
	for _, c := range word {
		if c == ',' {
			if group < 1 || group > 3 || (digits != group && group != 3) {
				return 0, false
			}
			group = 0
			continue
		}
		if c < '0' || c > '9' || digits >= 9 {
			return 0, false
		}
		digits++
		group++
		n = n*10 + int(c-'0')
	}
	if digits == 0 || (digits != group && group != 3) {
		return 0, false
	}
	return n, true
}

type measure struct {
	year  bool
	units map[string]bool
}

func request(s string) measure {
	var m measure
	for i, w := range strings.Fields(strings.ToLower(s)) {
		w = strings.TrimFunc(w, func(c rune) bool { return !unicode.IsLetter(c) })
		if w == "year" || i == 0 && w == "when" {
			m.year = true
		}
		switch w {
		case "feet", "foot", "mile", "miles", "ton", "tons", "acres", "acre", "species", "yards", "metres", "meters", "inches", "pounds", "kilometres", "kilometers", "francs", "dollars", "inhabitants", "population":
			if m.units == nil {
				m.units = map[string]bool{}
			}
			m.units[term([]byte(w))] = true
		}
	}
	return m
}

// A calendar clue rejects day, section and page numbers outside this
// range. Other clues favor measurements with a nearby matching unit.
func (m measure) weight(words [][]byte, mid int, n int) int {
	if m.year {
		if n < 1000 || n > 2099 {
			return 0
		}
		return 10
	}
	if len(m.units) == 0 {
		return 10
	}
	if mid+1 < len(words) && m.units[term(words[mid+1])] {
		return 16
	}
	if mid+2 < len(words) && m.units[term(words[mid+2])] {
		return 13
	}
	return 10
}
