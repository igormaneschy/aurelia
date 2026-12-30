package telegram

import (
	"strings"
	"testing"
)

// Adjacent paragraphs share one <p> with two <br> between them: the blank line of the classic format.
func TestRichAdjacentParagraphsShowBlankLine(t *testing.T) {
	doc := richMustRender(t, "Primeiro.\n\nSegundo.\n\nTerceiro.")
	want := "<p>Primeiro.<br><br>Segundo.<br><br>Terceiro.</p>"
	if doc.HTML != want {
		t.Fatalf("got %s, want %s", doc.HTML, want)
	}
}

// A paragraph after a list, and a list after a paragraph, each get one <br> as the gap between blocks.
func TestRichParagraphAndListHaveBlankLine(t *testing.T) {
	if got := richMustRender(t, "Antes.\n\n- um\n- dois").HTML; got != "<p>Antes.</p><ul><li>um</li><li>dois</li></ul>" {
		t.Fatalf("paragraph before list: got %s", got)
	}
	if got := richMustRender(t, "- um\n\nDepois.").HTML; got != "<ul><li>um</li></ul><br><p>Depois.</p>" {
		t.Fatalf("list before paragraph: got %s", got)
	}
}

// The same rule applies inside a quote and inside a details section.
func TestRichBlankLineInsideQuoteAndDetails(t *testing.T) {
	if got := richMustRender(t, "> A\n>\n> B").HTML; got != "<blockquote><p>A<br><br>B</p></blockquote>" {
		t.Fatalf("quote: got %s", got)
	}
	doc := richMustRender(t, "<details>\n<summary>S</summary>\n\nA\n\nB\n\n</details>")
	if !strings.Contains(doc.HTML, "<p>A<br><br>B</p>") {
		t.Fatalf("details: got %s", doc.HTML)
	}
}

// Headings, tables and code keep their own spacing: no break is added next to them.
func TestRichNoExtraBreakNextToHeading(t *testing.T) {
	if got := richMustRender(t, "# T\n\nA").HTML; got != "<h3>T</h3><p>A</p>" {
		t.Fatalf("got %s", got)
	}
}

// The separators are inline: a run of paragraphs keeps the block count the page would give it.
func TestRichParagraphJoinKeepsBlockCount(t *testing.T) {
	if doc := richMustRender(t, "a\n\nb\n\nc"); doc.Blocks != 3 {
		t.Fatalf("three paragraphs counted as %d blocks, want 3", doc.Blocks)
	}
}

// A list inside a quote and inside details: no separator before it, one bare separator after it.
func TestRichListInsideQuoteAndDetailsHasOneSeparator(t *testing.T) {
	if got := richMustRender(t, "> A\n>\n> - x\n>\n> B").HTML; got != "<blockquote><p>A</p><ul><li>x</li></ul><br><p>B</p></blockquote>" {
		t.Fatalf("quote: got %s", got)
	}
	doc := richMustRender(t, "<details>\n<summary>S</summary>\n\nA\n\n- x\n\nB\n\n</details>")
	if !strings.Contains(doc.HTML, "<p>A</p><ul><li>x</li></ul><br><p>B</p>") {
		t.Fatalf("details: got %s", doc.HTML)
	}
}

// A bare separator is a paragraph of its own in Telegram, so it counts as one block.
func TestRichBareSeparatorCountsAsBlock(t *testing.T) {
	if doc := richMustRender(t, "- a\n\nb"); doc.Blocks != 3 {
		t.Fatalf("list item, separator and paragraph must count 3 blocks, got %d", doc.Blocks)
	}
}

// Each cycle is one paragraph and one list, with a bare separator between a list and the next
// paragraph: 3n-1 blocks for n cycles. 167 cycles reach 500 and 168 (503 blocks) must be refused
// locally, before Telegram could refuse them.
func TestRichSeparatorsCountTowardLocalLimit(t *testing.T) {
	cycles := func(n int) string { return strings.TrimSuffix(strings.Repeat("p\n\n- x\n\n", n), "\n\n") }
	if doc := richMustRender(t, cycles(167)); doc.Blocks != 500 {
		t.Fatalf("167 cycles counted %d blocks, want 500", doc.Blocks)
	}
	richMustRefuse(t, cycles(168))
}
