package ids

import "testing"

func TestValid(t *testing.T) {
	const id = "7d3c2f6e-1d2a-4c55-9a8e-3b8f1f0a9b11"
	for value, want := range map[string]bool{id: true, "": false, "x": false, "urn:uuid:" + id: false, "{" + id + "}": false, "7d3c2f6e1d2a4c559a8e3b8f1f0a9b11": false, id[:35] + "\x00": false} {
		if Valid(value) != want {
			t.Errorf("Valid(%q) = %t", value, !want)
		}
	}
}
