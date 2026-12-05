//go:build wxhelper

package export

import "testing"

// The account that counts as "me" is a setting. There is deliberately no
// fallback that guesses a person from a name in the source: a personal
// identifier would ship in a public repository and a nickname is not stable.
func TestSelfAccountComesOnlyFromConfiguration(t *testing.T) {
	if warning := selfAccountWarning(""); warning == "" {
		t.Fatal("an unset account must produce a visible warning")
	}
	if warning := selfAccountWarning("   "); warning == "" {
		t.Fatal("a blank account must produce a visible warning")
	}
	if warning := selfAccountWarning("wxid_reader"); warning != "" {
		t.Fatalf("a configured account must not warn: %q", warning)
	}
}
