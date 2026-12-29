package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// The "Rede:" line states only what the job can reach. MCP grants and Bash are named as network
// paths whatever the web tools are.
func TestCronApprovalCardStatesNetworkAccessForEachCase(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		review cron.ApprovalReview
		want   string
	}{
		{
			name:   "no web tool and nothing else",
			review: cron.ApprovalReview{AllowedTools: []string{"Read"}, DeniedTools: cron.WebToolNames},
			want:   "Rede: nenhuma ferramenta web disponível.",
		},
		{
			name:   "no web tool with an MCP grant",
			review: cron.ApprovalReview{AllowedTools: []string{"Read"}, DeniedTools: cron.WebToolNames, MCPServers: []string{"calendar"}},
			want:   "Rede: nenhuma ferramenta web disponível. Servidores MCP concedidos podem acessar a rede.",
		},
		{
			name:   "no web tool with Bash",
			review: cron.ApprovalReview{AllowedTools: []string{"Read", "Bash"}, DeniedTools: cron.WebToolNames},
			want:   "Rede: nenhuma ferramenta web disponível. Bash pode acessar a rede.",
		},
		{
			name:   "with web tools",
			review: cron.ApprovalReview{AllowedTools: []string{"Read", "WebFetch"}},
			want:   "Rede: ferramentas web disponíveis WebFetch, code_search, fetch_content, get_search_content; elas acessam a rede.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			review := tc.review
			text, err := formatCronApproval(&review)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(text, "\n"+tc.want+"\n") {
				t.Fatalf("card lacks the Rede line %q:\n%s", tc.want, text)
			}
		})
	}
}
