package trial

import "testing"

func TestReduce(t *testing.T) {
	for _, test := range []struct {
		op    string
		words []string
		want  string
	}{
		{"min", []string{"(1841).", "1881,"}, "A"},
		{"max", []string{"900", "1,008", "500"}, "B"},
		{"min", []string{"81", "71", "61"}, "C"},
		{"min", []string{"2", "2"}, "?"},
		{"max", []string{"1500", "3", "1,500"}, "?"},
		{"max", []string{"7", "7", "8"}, "C"},
		{"min", []string{"7", "7", "6"}, "C"},
		{"min", []string{"1", "3", "3"}, "A"},
		{"max", []string{"1", "", "3"}, "?"},
		{"min", []string{"1", "3", "[missing]"}, "?"},
		{"max", []string{"-7", "1"}, "?"},
		{"min", []string{"10,50", "100"}, "?"},
		{"max", []string{"1", "2.3"}, "?"},
		{"average", []string{"1", "2"}, "?"},
		{"min", nil, "?"},
		{"max", []string{"1"}, "?"},
		{"min", []string{"1", "2", "3", "4"}, "?"},
	} {
		if got := Reduce(test.op, test.words); got != test.want {
			t.Errorf("Reduce(%q, %q) = %q, want %q", test.op, test.words, got, test.want)
		}
	}
}
