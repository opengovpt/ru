package ru

import "testing"

func TestValidNISS(t *testing.T) {
	for _, tc := range []struct {
		niss string
		want bool
	}{
		{"11234567892", true},  // worked example: the first ten digits sum to 367, 9 - 7 = 2
		{"10000000000", true},  // 29, 9 - 9 = 0
		{"12345678902", true},  // 447, 9 - 7 = 2
		{"20000000001", true},  // a legal person's: 58, 9 - 8 = 1
		{"11234567893", false}, // wrong check digit
		{"11234567829", false}, // two digits swapped
		{"30000000002", false}, // 87 gives 2, but no NISS starts with 3
		{"00000000009", false}, // 0 gives 9, but no NISS starts with 0
		{"1123456789", false},
		{"112345678921", false},
		{"1123456789a", false},
		{"1123456a892", false},
		{"", false},
	} {
		if got := ValidNISS(tc.niss); got != tc.want {
			t.Errorf("ValidNISS(%q) = %v, want %v", tc.niss, got, tc.want)
		}
	}
}

func TestFind(t *testing.T) {
	list := []Code{{"01", "Um"}, {"02", "Dois"}}
	if c, ok := Find(list, "02"); !ok || c.Name != "Dois" {
		t.Errorf("Find 02 = %v, %v", c, ok)
	}
	if _, ok := Find(list, "2"); ok {
		t.Error("Find took 2 for 02")
	}
}
