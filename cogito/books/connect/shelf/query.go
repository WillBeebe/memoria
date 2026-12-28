package shelf

// Searchable reports whether the ranker can use at least one term.
// Unusable model queries can be withheld without aborting a whole batch.
func Searchable(clue string) bool {
	_, err := makeLexicon([]Query{{Clue: clue}})
	return err == nil
}
