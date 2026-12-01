package rules

import (
	"errors"
	"regexp"
)

var providerID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// CheckProviderID fails unless id can name an agent in a host's settings.
func CheckProviderID(id string) error {
	if !providerID.MatchString(id) {
		return errors.New("an id is lowercase letters, digits, - and _, starting with a letter or digit")
	}
	return nil
}
