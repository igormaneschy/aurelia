package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// The card's "Rede:" line must state the web tools the job really has: none when the web tools
// are denied, and the kept ones when WebFetch is granted.
func TestCronApprovalCardStatesWebAccessForEachCase(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		allowed []string
		denied  []string
		wantRed string
	}{
		{"web tools denied", []string{"Read"}, cron.WebToolNames, "Rede: nenhuma ferramenta web disponível; o job não acessa a rede."},
		{"WebFetch granted", []string{"Read", "WebFetch"}, nil, "Rede: ferramentas web disponíveis WebFetch, code_search, fetch_content, get_search_content; elas acessam a rede."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			review := &cron.ApprovalReview{AllowedTools: tc.allowed, DeniedTools: tc.denied}
			text, err := formatCronApproval(review)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(text, "\n"+tc.wantRed+"\n") {
				t.Fatalf("card lacks the Rede line %q:\n%s", tc.wantRed, text)
			}
		})
	}
}
