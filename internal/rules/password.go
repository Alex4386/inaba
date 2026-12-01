package rules

import (
	"fmt"
	"unicode/utf8"
)

// MinPassword is the fewest characters a password has, however it is set: onboarding, changing
// one's own, or an administrator creating or resetting an account. The web app's minPassword is
// the same number.
const MinPassword = 8

// CheckPassword fails unless password is long enough, counted in Unicode code points.
func CheckPassword(password string) error {
	if utf8.RuneCountInString(password) < MinPassword {
		return fmt.Errorf("a password is at least %d characters", MinPassword)
	}
	return nil
}
