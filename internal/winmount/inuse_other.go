//go:build !windows

package winmount

// ProcessesUsing is only implemented on Windows.
func ProcessesUsing(string, int) ([]string, error) { return nil, nil }
