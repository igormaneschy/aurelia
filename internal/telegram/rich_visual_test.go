package telegram

import "testing"

// The info line names the surface and the counts only: no text, chat id or token.
func TestRichSentLineCarriesOnlyCounts(t *testing.T) {
	got := richSentLine("usage", richDocument{Chars: 120, Blocks: 7})
	want := "telegram: rich message sent surface=usage chars=120 blocks=7"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
