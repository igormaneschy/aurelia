package telegram

import "testing"

// A: Markdown levels 1 and 2 are h3, 3 is h4, 4 is h5, 5 and 6 are h6.
func TestRichHeadingLevelsMapToH3ToH6(t *testing.T) {
	cases := map[string]string{
		"# a": "<h3>a</h3>", "## b": "<h3>b</h3>", "### c": "<h4>c</h4>",
		"#### d": "<h5>d</h5>", "##### e": "<h6>e</h6>", "###### f": "<h6>f</h6>",
	}
	for md, want := range cases {
		if doc := richMustRender(t, md); doc.HTML != want {
			t.Fatalf("%q: got %q, want %q", md, doc.HTML, want)
		}
	}
}
