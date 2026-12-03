package sevenzip

import (
	"context"
	"errors"
	"testing"
)

func TestCmdErrorPassword(t *testing.T) {
	fail := errors.New("exit status 2")
	for _, tc := range []struct {
		stderr          string
		password, maybe bool
	}{
		{"ERROR: Wrong password : a.txt", true, false},
		{"ERROR: x.7z\nCan not open encrypted archive. Wrong password?", true, false},
		{"ERROR: CRC Failed in encrypted file. Wrong password? : a.txt", true, true},
		{"ERROR: Data Error in encrypted file. Wrong password? : a.txt", true, true},
		// a definite wrong password wins over an ambiguous one
		{"ERROR: Data Error in encrypted file. Wrong password? : a.txt\nERROR: Wrong password : b.txt", true, false},
		{"ERROR: CRC Failed : a.txt", false, false},
	} {
		err := cmdError(context.Background(), fail, tc.stderr)
		if got := errors.Is(err, ErrPassword); got != tc.password {
			t.Errorf("%q: ErrPassword = %v, want %v", tc.stderr, got, tc.password)
		}
		if got := errors.Is(err, ErrPasswordOrData); got != tc.maybe {
			t.Errorf("%q: ErrPasswordOrData = %v, want %v", tc.stderr, got, tc.maybe)
		}
	}
}
