package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func processarMensagem(ctx context.Context, phone, texto, replyID string) {
	c, ok := estadoDe(phone)
	if !ok {
		c = novoEstado(phone)
		sendText(phone, mensagemBoasVindas())
		salvarEstados()
		return
	}
	c.AtualizadoEm = time.Now()

	switch c.Passo {
	case passoTriagem:
		resposta, iniciar, err := perguntarGemini(ctx, c.HistoricoIA, texto)
		if err != nil {
			log.Println("erro ao consultar IA:", err)
			sendText(phone, "Desculpe, tive um problema para responder agora. Pode repetir?")
			return
		}
		c.HistoricoIA = append(c.HistoricoIA,
			turnoIA{Papel: "user", Texto: texto},
			turnoIA{Papel: "model", Texto: resposta},
		)
		if len(c.HistoricoIA) > 12 {
			c.HistoricoIA = c.HistoricoIA[len(c.HistoricoIA)-12:]
		}
		sendText(phone, resposta)
		if iniciar {
			c.Passo = passoNome
			perguntarNome(phone)
		}

	case passoNome:
		if erro := nomeInvalidoPorque(texto); erro != "" {
			sendText(phone, erro)
			perguntarNome(phone)
			return
		}
		c.Nome = texto
		c.Passo = passoEmail
		perguntarEmail(phone)

	case passoEmail:
		if !emailValido(texto) {
			sendText(phone, "Email inválido. Envie um email válido.")
			perguntarEmail(phone)
			return
		}
		c.Email = texto
		c.Passo = passoPessoas
		perguntarPessoas(phone)

	case passoPessoas:
		n, ok := numeroPessoasValido(texto)
		if !ok {
			sendText(phone, fmt.Sprintf("Informe um número de pessoas válido (até %d).", maxPessoas))
			perguntarPessoas(phone)
			return
		}
		c.Pessoas = n
		total, _ := strconv.Atoi(n)
		sendText(phone, infoTipologia(total))
		c.Passo = passoEntrada
		perguntarEntrada(phone)

	case passoEntrada:
		data, ok := parseData(texto)
		if !ok {
			sendText(phone, "Data inválida. Envie no formato dd/mm/aaaa.")
			perguntarEntrada(phone)
			return
		}
		if data < time.Now().In(lisboa).Format("2006-01-02") {
			sendText(phone, "A data de entrada não pode ser anterior a hoje.")
			perguntarEntrada(phone)
			return
		}
		c.Entrada = data
		c.Passo = passoSaida
		perguntarSaida(phone)

	case passoSaida:
		data, ok := dataSaidaDeDuracao(texto, c.Entrada)
		if !ok {
			sendText(phone, "Duração inválida. Informe em meses ou anos, ex.: \"6 meses\" ou \"1 ano\".")
			perguntarSaida(phone)
			return
		}
		c.Saida = data
		c.Passo = passoAnimais
		perguntarAnimais(phone)

	case passoAnimais:
		sim, ok := simNaoDoID(replyID)
		if !ok {
			sim, ok = simNaoDoTexto(texto)
		}
		if !ok {
			perguntarAnimais(phone)
			return
		}
		c.Animais = sim
		c.Passo = passoFumador
		perguntarFumador(phone)

	case passoFumador:
		sim, ok := simNaoDoID(replyID)
		if !ok {
			sim, ok = simNaoDoTexto(texto)
		}
		if !ok {
			perguntarFumador(phone)
			return
		}
		c.Fumador = sim
		c.Passo = passoOcupacoes
		perguntarOcupacoes(phone, c)

	case passoOcupacoes:
		ocupacao, ok := ocupacaoDoID(replyID)
		if !ok {
			ocupacao, ok = ocupacaoDoTexto(texto)
		}
		if !ok {
			perguntarOcupacoes(phone, c)
			return
		}
		c.Ocupacoes = append(c.Ocupacoes, ocupacao)
		total, _ := strconv.Atoi(c.Pessoas)
		if len(c.Ocupacoes) < total {
			perguntarOcupacoes(phone, c)
			return
		}
		c.Passo = passoZona
		perguntarZona(phone)

	case passoZona:
		if replyID != "pular" && !ehPular(texto) && texto != "" {
			c.Zona = texto
		}
		c.Passo = passoObservacoes
		perguntarObservacoes(phone)

	case passoObservacoes:
		if replyID != "pular" && !ehPular(texto) && texto != "" {
			c.Observacoes = texto
		}
		c.Passo = passoConfirmacao
		perguntarConfirmacao(phone, c)

	case passoConfirmacao:
		switch confirmacaoDoTexto(texto) {
		case "confirmar":
			finalizarCadastro(ctx, phone, c)
		case "recomecar":
			*c = cadastro{Passo: passoNome, AtualizadoEm: time.Now()}
			perguntarNome(phone)
		default:
			perguntarConfirmacao(phone, c)
		}
	}

	salvarEstados()
}

func perguntarNome(phone string) {
	sendText(phone, "Qual o seu nome completo?")
}

func perguntarEmail(phone string) {
	sendText(phone, "Qual o seu email?")
}

func perguntarEntrada(phone string) {
	sendText(phone, "Qual a data prevista de entrada? (dd/mm/aaaa)")
}

func perguntarSaida(phone string) {
	sendText(phone, "Qual a duração mínima prevista da estadia? (ex.: \"6 meses\" ou \"1 ano\")")
}

func perguntarAnimais(phone string) {
	sendText(phone, "Tem animais domésticos?\n1. Sim\n2. Não")
}

func perguntarFumador(phone string) {
	sendText(phone, "É fumador?\n1. Sim\n2. Não")
}

func perguntarPessoas(phone string) {
	sendText(phone, "Para quantas pessoas procura alojamento?")
}

func infoTipologia(pessoas int) string {
	switch {
	case pessoas <= 2:
		return "Para esse número de pessoas, pode ser tipologia a partir de T0."
	case pessoas <= 4:
		return "Para esse número de pessoas, pode ser a partir de T2."
	default:
		return "Para esse número de pessoas, tem que ser pelo menos T3."
	}
}

const opcoesOcupacao = "1. Trabalhador(a)\n2. Estudante"

func perguntarOcupacoes(phone string, c *cadastro) {
	total, _ := strconv.Atoi(c.Pessoas)
	if total <= 1 {
		sendText(phone, "É trabalhador(a) ou estudante?\n"+opcoesOcupacao)
		return
	}
	n := len(c.Ocupacoes) + 1
	sendText(phone, fmt.Sprintf("Pessoa %d de %d: é trabalhador(a) ou estudante?\n%s", n, total, opcoesOcupacao))
}

func perguntarZona(phone string) {
	sendText(phone, "Qual a zona da Covilhã onde vai trabalhar/estudar? Se não souber, digite 0.")
}

func perguntarObservacoes(phone string) {
	sendText(phone, "Tem alguma observação que ache pertinente referir? Se não tiver, digite 0.")
}

func perguntarConfirmacao(phone string, c *cadastro) {
	sendText(phone, resumoCadastro("Confira os dados antes de enviar:", c)+"\nEstá tudo certo?\n1. Confirmar\n2. Recomeçar")
}

func resumoCadastro(cabecalho string, c *cadastro) string {
	var sb strings.Builder
	sb.WriteString(cabecalho + "\n")
	sb.WriteString("Nome: " + c.Nome + "\n")
	sb.WriteString("Email: " + c.Email + "\n")
	sb.WriteString("Pessoas: " + c.Pessoas + "\n")
	sb.WriteString("Entrada: " + formatarDataBR(c.Entrada) + "\n")
	sb.WriteString("Saída: " + formatarDataBR(c.Saida) + "\n")
	sb.WriteString("Animais: " + simNaoLegivel(c.Animais) + "\n")
	sb.WriteString("Fumador: " + simNaoLegivel(c.Fumador) + "\n")
	if len(c.Ocupacoes) > 0 {
		sb.WriteString("Ocupação: " + strings.Join(ocupacoesLegiveis(c.Ocupacoes), ", ") + "\n")
	}
	if c.Zona != "" {
		sb.WriteString("Zona: " + c.Zona + "\n")
	}
	if c.Observacoes != "" {
		sb.WriteString("Observações: " + c.Observacoes + "\n")
	}
	return sb.String()
}

func formatarDataBR(data string) string {
	t, err := time.Parse("2006-01-02", data)
	if err != nil {
		return data
	}
	return t.Format("02/01/2006")
}

func simNaoLegivel(v string) string {
	if v == "sim" {
		return "Sim"
	}
	return "Não"
}

func ocupacoesLegiveis(vs []string) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = strings.ToUpper(v[:1]) + v[1:]
	}
	return out
}

func finalizarCadastro(ctx context.Context, phone string, c *cadastro) {
	row := map[string]any{
		"phone":        phone,
		"nome":         nilIfEmpty(c.Nome),
		"email":        nilIfEmpty(c.Email),
		"data_entrada": c.Entrada,
		"data_saida":   c.Saida,
		"animais":      c.Animais == "sim",
		"fumador":      c.Fumador == "sim",
		"pessoas":      nilIfEmpty(c.Pessoas),
		"ocupacoes":    c.Ocupacoes,
		"zona":         nilIfEmpty(c.Zona),
		"observacoes":  nilIfEmpty(c.Observacoes),
	}

	id, err := supaUpsert("leads", row)
	if err != nil {
		log.Println("erro ao gravar:", err)
		sendText(phone, "Tivemos um problema a registar os seus dados. A nossa equipa entra em contacto por aqui.")
	} else {
		sendText(phone, "Obrigado, ficou registado. Vamos confirmar a disponibilidade e enviamos as opções por aqui.")
	}

	notificarEquipe(phone, id, c)
	removerEstado(phone)
}

func notificarEquipe(phone string, id int64, c *cadastro) {
	numeros := os.Getenv("ADMIN_PHONES")
	if numeros == "" {
		return
	}
	idTexto := "?"
	if id > 0 {
		idTexto = strconv.FormatInt(id, 10)
	}
	relatorio := fmt.Sprintf("Novo cadastro #%s (%s):\n%s", idTexto, phone, resumoCadastro("Resumo:", c))
	for _, n := range strings.Split(numeros, ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if err := sendText(n, relatorio); err != nil {
			log.Println("erro ao notificar equipe:", n, err)
		}
	}
}

var regexNumero = regexp.MustCompile(`\d`)

// nomeInvalidoPorque retorna o motivo da rejeição, ou "" se o nome for válido.
func nomeInvalidoPorque(texto string) string {
	texto = strings.TrimSpace(texto)
	if regexNumero.MatchString(texto) {
		return "O nome não pode conter números."
	}
	if len(strings.Fields(texto)) < 2 {
		return "Envie o nome completo (nome e sobrenome)."
	}
	return ""
}

var regexEmail = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func emailValido(texto string) bool {
	return regexEmail.MatchString(strings.TrimSpace(texto))
}

const maxPessoas = 10

func numeroPessoasValido(texto string) (string, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(texto))
	if err != nil || n <= 0 || n > maxPessoas {
		return "", false
	}
	return strconv.Itoa(n), true
}

func simNaoDoID(id string) (string, bool) {
	switch id {
	case "sim", "nao":
		return id, true
	}
	return "", false
}

func simNaoDoTexto(texto string) (string, bool) {
	switch normalizar(texto) {
	case "sim", "s", "yes", "y", "1":
		return "sim", true
	case "nao", "n", "no", "2":
		return "nao", true
	}
	return "", false
}

func ehPular(texto string) bool {
	switch normalizar(texto) {
	case "pular", "saltar", "nao", "n", "0":
		return true
	}
	return false
}

// normalizar remove acentos e caixa alta pra tolerar erros comuns de
// digitação no celular (ex.: "Não", "NAO", "nao" devem valer o mesmo).
func normalizar(texto string) string {
	texto = strings.ToLower(strings.TrimSpace(texto))
	return removedorAcentos.Replace(texto)
}

var removedorAcentos = strings.NewReplacer(
	"á", "a", "à", "a", "ã", "a", "â", "a",
	"é", "e", "ê", "e",
	"í", "i",
	"ó", "o", "õ", "o", "ô", "o",
	"ú", "u",
	"ç", "c",
)

func confirmacaoDoTexto(texto string) string {
	switch normalizar(texto) {
	case "confirmar", "sim", "s", "ok", "1":
		return "confirmar"
	case "recomecar", "nao", "n", "2":
		return "recomecar"
	}
	return ""
}

func ocupacaoDoID(id string) (string, bool) {
	switch id {
	case "trabalhador", "estudante":
		return id, true
	}
	return "", false
}

func ocupacaoDoTexto(texto string) (string, bool) {
	switch normalizar(texto) {
	case "trabalhador", "trabalhadora", "trabalho", "1":
		return "trabalhador", true
	case "estudante", "estudo", "2":
		return "estudante", true
	}
	return "", false
}

var formatosData = []string{"02/01/2006", "2/1/2006", "2006-01-02"}

func parseData(texto string) (string, bool) {
	texto = strings.TrimSpace(texto)
	for _, f := range formatosData {
		if t, err := time.Parse(f, texto); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

var regexDuracao = regexp.MustCompile(`(?i)^(\d+)\s*(mes|meses|mês|mêses|ano|anos)$`)

func parseDuracaoMeses(texto string) (int, bool) {
	m := regexDuracao.FindStringSubmatch(strings.TrimSpace(texto))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	if strings.HasPrefix(strings.ToLower(m[2]), "ano") {
		return n * 12, true
	}
	return n, true
}

func dataSaidaDeDuracao(texto, entrada string) (string, bool) {
	meses, ok := parseDuracaoMeses(texto)
	if !ok {
		return "", false
	}
	t, err := time.Parse("2006-01-02", entrada)
	if err != nil {
		return "", false
	}
	return t.AddDate(0, meses, 0).Format("2006-01-02"), true
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
