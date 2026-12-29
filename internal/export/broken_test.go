package export

import "testing"

// A plugin that never worked has no thinkers, so the catalogue does not change.
func TestABrokenPluginMakesTheExportOutdated(t *testing.T) {
	t.Parallel()
	code := func(broken ...BrokenPlugin) string {
		written, err := New(Options{BrokenPlugins: broken}).Code()
		if err != nil {
			t.Fatal(err)
		}
		return written
	}
	works, fails, other := code(), code(BrokenPlugin{Name: "acme", Reason: "a"}), code(BrokenPlugin{Name: "acme", Reason: "b"})
	if works == fails || fails == other || fails != code(BrokenPlugin{Name: "acme", Reason: "a"}) {
		t.Errorf("got %s, %s, %s", works, fails, other)
	}
}
