package trial

import (
	"github.com/WillBeebe/memoria/cogito/books/connect/internal/policy"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
)

// Reduce keeps the best value and its source plus a tie flag. Fail closed
// if anything is missing or if the model did not select a valid operation.
func Reduce(op string, words []string) string {
	if op != "min" && op != "max" || len(words) < 2 || len(words) > 3 {
		return "?"
	}
	leader, best, tie := -1, 0, false
	for i, w := range words {
		value, ok := shelf.Integer(w)
		if !ok {
			return "?"
		}
		leads, err := policy.Leads(uint64(value), uint64(best), op == "max")
		if err != nil {
			return "?"
		}
		if leader == -1 || leads {
			leader, best, tie = i, value, false
		} else if value == best {
			tie = true
		}
	}
	if tie {
		return "?"
	}
	return string(rune('A' + leader))
}
