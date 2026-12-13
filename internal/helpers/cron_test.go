package helpers

import "testing"

func TestValidateCron(t *testing.T) {
	for _, c := range []string{"0 3 * * *", "* * * * *", "1-59/2 * * * *", "30 2 * * 1-5"} {
		if err := ValidateCron(c); err != nil {
			t.Errorf("ValidateCron(%q): unexpected error: %v", c, err)
		}
	}
	for _, c := range []string{"", "0 3 * *", "0 3 * * * *", "61 * * * *", "0 25 * * *", "@daily", "every day"} {
		if err := ValidateCron(c); err == nil {
			t.Errorf("ValidateCron(%q): expected error, got nil", c)
		}
	}
}
