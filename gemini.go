package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

const geminiModelo = "gemini-3.6-flash"

// marcadorIniciarCadastro é o sinal que a IA inclui na resposta quando o
// usuário demonstra interesse em avançar com o aluguel. Não é mostrado ao
// usuário; só serve pra código decidir quando trocar pro fluxo estruturado.
const marcadorIniciarCadastro = "[INICIAR_CADASTRO]"

const promptSistemaIA = `Você é o assistente de atendimento da ImogestSolutions, uma imobiliária que aluga imóveis na zona da Covilhã, Portugal, por WhatsApp.
Responda sempre em português de Portugal (PT-PT), nunca em português do Brasil.
O potencial cliente obteve o contacto em algum dos anúncios que temos disponíveis. Devemos questionar qual o apartamento que lhe suscitou interesse, para que a pessoa indique a rua, preço, ou outro dado qualquer que nos permita identificar qual o imóvel em questão. Se a pessoa não souber, então questionar: para quantas pessoas seria o imóvel, qual a data de entrada prevista, qual a duração mínima da estadia ( aproximada) e se é tabalhador(es) ou estudante(s).
Mediante a resposta, ir ao catálogo: https://myimogest.netlify.app/catalog/imoveis e identificar por esta ordem: tipologia pretendida. Copiar o link do imóvel ( a variável no site chama-se “link”  e enviar este link para que a pessoa possa ver fotos e condições.

Responda de forma breve, simpática e direta às perguntas do usuário sobre os apartamentos, valores, zona, condições, etc. Se não souber uma informação específica, diga que registámos a questão e que iremos encaminhar para que seja contactada. Grande parte das questões que possam ser colocadas estarão na descrição de cada um dos link's dos imóveis.

Quando o usuário demonstrar que quer avançar com um pedido de arrendamento (por exemplo: dizer que quer alugar, reservar, arrendar,  se candidatar, ou pedir para começar o cadastro), termine sua resposta com a marca ` + marcadorIniciarCadastro + ` sozinha, em uma linha no final. Só inclua essa marca quando o usuário realmente expressar essa intenção — não inclua em respostas a perguntas comuns.`

type turnoIA struct {
	Papel string `json:"papel"` // "user" ou "model"
	Texto string `json:"texto"`
}

type geminiParte struct {
	Text string `json:"text"`
}

type geminiConteudo struct {
	Role  string        `json:"role,omitempty"`
	Parts []geminiParte `json:"parts"`
}

type geminiRequisicao struct {
	Contents          []geminiConteudo `json:"contents"`
	SystemInstruction geminiConteudo   `json:"systemInstruction"`
}

type geminiResposta struct {
	Candidates []struct {
		Content geminiConteudo `json:"content"`
	} `json:"candidates"`
}

// perguntarGemini manda o histórico da conversa de triagem + a mensagem nova
// pro Gemini e retorna a resposta (já sem o marcador) e se o usuário
// demonstrou intenção de iniciar o cadastro.
func perguntarGemini(ctx context.Context, historico []turnoIA, mensagem string) (resposta string, iniciarCadastro bool, err error) {
	contents := make([]geminiConteudo, 0, len(historico)+1)
	for _, t := range historico {
		contents = append(contents, geminiConteudo{Role: t.Papel, Parts: []geminiParte{{Text: t.Texto}}})
	}
	contents = append(contents, geminiConteudo{Role: "user", Parts: []geminiParte{{Text: mensagem}}})

	corpo, err := json.Marshal(geminiRequisicao{
		Contents:          contents,
		SystemInstruction: geminiConteudo{Parts: []geminiParte{{Text: promptSistemaIA}}},
	})
	if err != nil {
		return "", false, err
	}

	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", geminiModelo)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(corpo))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", os.Getenv("GEMINI_API_KEY"))

	res, err := httpCliente.Do(req)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()

	var buf bytes.Buffer
	buf.ReadFrom(res.Body)
	if res.StatusCode >= 300 {
		return "", false, fmt.Errorf("gemini api status %d: %s", res.StatusCode, buf.String())
	}

	var gr geminiResposta
	if err := json.Unmarshal(buf.Bytes(), &gr); err != nil {
		return "", false, err
	}
	if len(gr.Candidates) == 0 || len(gr.Candidates[0].Content.Parts) == 0 {
		return "", false, fmt.Errorf("gemini: resposta vazia")
	}

	texto := gr.Candidates[0].Content.Parts[0].Text
	if strings.Contains(texto, marcadorIniciarCadastro) {
		iniciarCadastro = true
		texto = strings.TrimSpace(strings.ReplaceAll(texto, marcadorIniciarCadastro, ""))
	}
	return texto, iniciarCadastro, nil
}
