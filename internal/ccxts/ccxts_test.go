//go:build darwin

package ccxts

import (
	"errors"
	"testing"
)

func TestMatchesGoXTS(t *testing.T) {
	if err := SelfTest(); err != nil {
		if errors.Is(err, ErrUnsupported) {
			t.Skipf("CommonCrypto XTS is not available: %v", err)
		}
		t.Fatal(err)
	}
}
