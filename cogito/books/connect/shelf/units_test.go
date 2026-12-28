package shelf

import "testing"

func TestIntegerFormatting(t *testing.T) {
	for word, want := range map[string]int{
		"1,005,": 1005, "“100,010,100.”": 100010100, "£3,142": 3142,
		"21st": 21, "3rd": 3, "9th,": 9,
	} {
		if n, ok := Integer(word); !ok || n != want {
			t.Errorf("Integer(%q) = %d, %v, want %d, true", word, n, ok, want)
		}
	}
	for _, word := range []string{
		"-5", "−5", "(+5)", "±5", "−£45", "5-", "1e2", ".5", "5½", "two 4",
		",123", "1234,567", "1,00", "1,,010", "10,03,211", "1,234,5",
		"1,000,000,000", "0000000000",
	} {
		if n, ok := Integer(word); ok {
			t.Errorf("Integer(%q) accepted %d", word, n)
		}
	}
}
