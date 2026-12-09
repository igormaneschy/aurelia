package main

import "strings"

var fileIntentAccents = strings.NewReplacer(
	"á", "a", "à", "a", "ã", "a", "â", "a",
	"é", "e", "ê", "e", "í", "i",
	"ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c",
)

var fileDeliveryVerbs = []string{
	"download", "descarreg", "baixar", "baixe",
	"envie", "enviar", "mande", "mandar", "me de", "me da",
	"quero receber", "anexe", "anexar",
}

var fileExportVerbs = []string{
	"exporte", "exportar", "exporta",
}

var fileCreationVerbs = []string{
	"crie", "criar", "cria ", "gere", "gerar", "gera ",
	"salve", "salvar", "salva ", "produza", "produzir",
	"monte", "montar", "faca", "fazer",
}

var fileDocumentNouns = []string{
	"arquivo", "ficheiro", "documento", "relatorio", "planilha",
	"csv", "pdf", "docx", "xlsx", "pptx", "txt", "markdown",
	"imagem", "screenshot", "contrato", "orcamento", "ata",
}

// wantsFileDelivery reports whether the user explicitly asked for a file to be
// created for delivery or to be downloaded. Incidental files written during
// code work must not produce download cards.
func wantsFileDelivery(text string) bool {
	normalized := strings.ToLower(fileIntentAccents.Replace(strings.TrimSpace(text)))
	normalized = strings.Join(strings.Fields(normalized), " ")
	if normalized == "" {
		return false
	}
	if containsAny(normalized, fileDeliveryVerbs) || containsAny(normalized, fileExportVerbs) {
		return true
	}
	return containsAny(normalized, fileCreationVerbs) && containsAny(normalized, fileDocumentNouns)
}

func containsAny(text string, values []string) bool {
	for _, value := range values {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}
