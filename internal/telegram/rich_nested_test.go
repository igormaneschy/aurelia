package telegram

import (
	"strings"
	"testing"
)

// Nested anchors: an anchor inside an anchor is invalid for the rich page, so a link, autolink or
// image inside a link shows only its text (or its URL as text when it has none).

func richCountAnchors(html string) int { return strings.Count(html, "<a ") }

func TestRichLinkedImageHasNoNestedAnchor(t *testing.T) {
	doc := richMustRender(t, "[![a](https://img.example/i.png)](https://x.example)")
	if err := richWellFormed(doc.HTML); err != nil {
		t.Fatalf("%v in %s", err, doc.HTML)
	}
	if richCountAnchors(doc.HTML) != 1 || !strings.Contains(doc.HTML, ">a</a>") {
		t.Fatalf("want one anchor around the text a, got %s", doc.HTML)
	}
}

func TestRichAutoLinkInsideLinkShowsTextOnly(t *testing.T) {
	doc := richMustRender(t, "[see <https://a.example>](https://b.example)")
	if err := richWellFormed(doc.HTML); err != nil {
		t.Fatalf("%v in %s", err, doc.HTML)
	}
	if richCountAnchors(doc.HTML) != 1 {
		t.Fatalf("want one anchor, got %s", doc.HTML)
	}
}

func TestRichEmptyImageInsideLinkShowsURLText(t *testing.T) {
	doc := richMustRender(t, "[![](https://img.example/i.png)](https://x.example)")
	if err := richWellFormed(doc.HTML); err != nil {
		t.Fatalf("%v in %s", err, doc.HTML)
	}
	if richCountAnchors(doc.HTML) != 1 || !strings.Contains(doc.HTML, "https://img.example/i.png</a>") {
		t.Fatalf("want the image URL as the anchor text, got %s", doc.HTML)
	}
}

// The page shows details only with a summary, so a details without one goes classic.
func TestRichRefusesDetailsWithoutSummary(t *testing.T) {
	richMustRefuse(t, "<details>\n\ntexto\n\n</details>")
}
