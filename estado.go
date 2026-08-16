package main

import (
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"
)

type passo int

const (
	passoNome passo = iota
	passoEmail
	passoPessoas
	passoEntrada
	passoSaida
	passoAnimais
	passoFumador
	passoOcupacoes
	passoZona
	passoObservacoes
	passoConfirmacao

	// passoTriagem fica no fim de propósito: se ficasse com valor 0 (o
	// zero-value de passo), estados antigos persistidos em estados.json sem
	// esse campo seriam lidos como se estivessem em triagem. Adicionado no
	// fim, o zero-value continua sendo passoNome como sempre foi.
	passoTriagem
)

type cadastro struct {
	Passo        passo
	Nome         string
	Email        string
	Entrada      string
	Saida        string
	Animais      string
	Fumador      string
	Pessoas      string
	Ocupacoes    []string
	Zona         string
	Observacoes  string
	HistoricoIA  []turnoIA
	AtualizadoEm time.Time
}

var (
	estadosMu sync.Mutex
	estados   = map[string]*cadastro{}
)

func estadoDe(phone string) (*cadastro, bool) {
	estadosMu.Lock()
	defer estadosMu.Unlock()
	c, ok := estados[phone]
	return c, ok
}

func novoEstado(phone string) *cadastro {
	estadosMu.Lock()
	defer estadosMu.Unlock()
	c := &cadastro{Passo: passoTriagem, AtualizadoEm: time.Now()}
	estados[phone] = c
	return c
}

func removerEstado(phone string) {
	estadosMu.Lock()
	defer estadosMu.Unlock()
	delete(estados, phone)
}

const tempoAbandono = 24 * time.Hour

// limparEstadosAbandonados roda periodicamente e remove cadastros que pararam
// de responder, evitando estado preso pra sempre e o arquivo em disco crescendo à toa.
func limparEstadosAbandonados() {
	for {
		time.Sleep(30 * time.Minute)

		estadosMu.Lock()
		agora := time.Now()
		var removidos int
		for phone, c := range estados {
			if agora.Sub(c.AtualizadoEm) > tempoAbandono {
				delete(estados, phone)
				removidos++
			}
		}
		estadosMu.Unlock()

		if removidos > 0 {
			log.Printf("removidos %d cadastros abandonados (sem resposta há mais de %s)", removidos, tempoAbandono)
			salvarEstados()
		}
	}
}

const arquivoEstados = "estados.json"

func salvarEstados() {
	estadosMu.Lock()
	dados, err := json.Marshal(estados)
	estadosMu.Unlock()
	if err != nil {
		log.Println("erro ao serializar estados:", err)
		return
	}

	tmp := arquivoEstados + ".tmp"
	if err := os.WriteFile(tmp, dados, 0600); err != nil {
		log.Println("erro ao salvar estados em disco:", err)
		return
	}
	if err := os.Rename(tmp, arquivoEstados); err != nil {
		log.Println("erro ao substituir arquivo de estados:", err)
	}
}

func carregarEstados() {
	dados, err := os.ReadFile(arquivoEstados)
	if err != nil {
		return
	}
	estadosMu.Lock()
	defer estadosMu.Unlock()
	if err := json.Unmarshal(dados, &estados); err != nil {
		log.Println("erro ao carregar estados salvos:", err)
	}
}

var (
	travasMu sync.Mutex
	travas   = map[string]*sync.Mutex{}
)

// travaDoTelefone serializa o processamento de mensagens do mesmo número,
// evitando que duas mensagens quase simultâneas mexam no mesmo cadastro ao mesmo tempo.
func travaDoTelefone(phone string) *sync.Mutex {
	travasMu.Lock()
	defer travasMu.Unlock()
	m, ok := travas[phone]
	if !ok {
		m = &sync.Mutex{}
		travas[phone] = m
	}
	return m
}
