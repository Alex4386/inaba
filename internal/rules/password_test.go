package rules

import "testing"

func TestCheckPassword(t *testing.T) {
	// Counted in code points, as a person types them, not bytes: eight Hangul syllables are enough.
	for _, ok := range []string{"12345678", "비밀번호비밀번호", "a b c de"} {
		if err := CheckPassword(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1234567", "비밀번호비밀번"} {
		if CheckPassword(bad) == nil {
			t.Errorf("%q taken", bad)
		}
	}
}
