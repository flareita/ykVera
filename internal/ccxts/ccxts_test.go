//go:build darwin

package ccxts

import "testing"

func TestMatchesGoXTS(t *testing.T) {
	if err := SelfTest(); err != nil {
		t.Fatal(err)
	}
}
