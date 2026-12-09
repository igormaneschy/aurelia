package main

import "testing"

func TestWantsFileDelivery(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"crie um arquivo com o relatório", true},
		{"gere um relatório em PDF", true},
		{"faça uma planilha com os dados", true},
		{"salve o resultado em um ficheiro", true},
		{"me envie o relatório", true},
		{"quero descarregar o documento", true},
		{"exporte os dados", true},
		{"corrija o arquivo de configuração", false},
		{"adicione testes ao projeto", false},
		{"analise este arquivo", false},
		{"crie um teste para o parser", false},
		{"rode os testes e corrija o código", false},
		{"", false},
	}
	for _, test := range tests {
		if got := wantsFileDelivery(test.text); got != test.want {
			t.Errorf("wantsFileDelivery(%q) = %v, want %v", test.text, got, test.want)
		}
	}
}
