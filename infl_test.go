package kindlegen

import "testing"

// Rules observed in kindlegen 2.9 output.
func TestInflRule(t *testing.T) {
	for _, c := range []struct{ base, form, want string }{
		{"apple", "apples", "\x02s"},
		{"run", "running", "\x02gnin"},
		{"run", "ran", "\x02na\x03nu"},
		{"go", "went", "\x01went\x04go"},
		{"go", "goes", "\x02se"},
		{"happy", "unhappy", "\x01un"},
		{"happy", "happier", "\x02rei\x03y"},
		{"mouse", "mice", "\x02eci\x03esuo"},
		{"Run", "run", "\x01r\x04R"},
		{"Run", "RUN", "\x02NU\x03nu"},
		{"Run", "runs", "\x01r\x04R\x02s"},
		{"Run", "running", "\x01r\x04R\x02gnin"},
		{"Run", "ran", "\x01ra\x04Ru"},
		{"café", "cafe", "\x02e\x03\xa9\xc3"},
		{"be", "been", "\x02ne"},
		{"be", "is", "\x01is\x04be"},
		{"aa", "aaa", "\x02a"},
	} {
		if got := string(inflRule(c.base, c.form)); got != c.want {
			t.Errorf("inflRule(%q, %q) = %q, want %q", c.base, c.form, got, c.want)
		}
	}
}
