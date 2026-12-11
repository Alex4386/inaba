package rules

// Withdrawal is a notification the server took back: the tag it was shown with, and the server's time,
// in Unix milliseconds, it was withdrawn at.
type Withdrawal struct {
	Tag    string `json:"tag"`
	Before int64  `json:"before"`
}

// Shown is a notification a device shows: its tag, and the server's time it was sent at (Unix ms), 0
// for one shown by an older version, which did not keep it.
type Shown struct {
	Tag string `json:"tag"`
	At  int64  `json:"at"`
}

// Withdrawn answers which of shown, by index, the withdrawals remove: those whose tag is listed and that
// were sent no later than it was withdrawn. Both times are the server's, so a device's clock does not
// matter, and a question asked again after the first was answered stays.
func Withdrawn(shown []Shown, ws []Withdrawal) []int {
	gone := []int{}
	for i, n := range shown {
		for _, w := range ws {
			if n.Tag == w.Tag && n.At <= w.Before {
				gone = append(gone, i)
				break
			}
		}
	}
	return gone
}
