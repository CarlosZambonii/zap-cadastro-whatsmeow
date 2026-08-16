package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

func supaUpsert(table string, row map[string]any) (int64, error) {
	url := fmt.Sprintf("%s/rest/v1/%s?on_conflict=phone",
		os.Getenv("SUPABASE_URL"), table)

	b, err := json.Marshal([]map[string]any{row})
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}

	key := os.Getenv("SUPABASE_KEY")
	req.Header.Set("apikey", key)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "resolution=merge-duplicates,return=representation")

	res, err := httpCliente.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()

	var buf bytes.Buffer
	buf.ReadFrom(res.Body)

	if res.StatusCode >= 300 {
		return 0, fmt.Errorf("supabase %d: %s", res.StatusCode, buf.String())
	}

	var linhas []struct {
		Id int64 `json:"id"`
	}
	if err := json.Unmarshal(buf.Bytes(), &linhas); err != nil || len(linhas) == 0 {
		return 0, nil
	}
	return linhas[0].Id, nil
}

// mensagemJaProcessada tenta registar o id da mensagem em mensagens_processadas.
// Se o id já existir (o whatsmeow reentregou a mesma mensagem após reconexão),
// o insert é ignorado e o retorno é true. Fica em Supabase, e não em memória,
// pra sobreviver a reinícios do processo.
func mensagemJaProcessada(id string) (bool, error) {
	if id == "" {
		return false, nil
	}

	url := fmt.Sprintf("%s/rest/v1/mensagens_processadas", os.Getenv("SUPABASE_URL"))
	b, err := json.Marshal([]map[string]any{{"id": id}})
	if err != nil {
		return false, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(b))
	if err != nil {
		return false, err
	}

	key := os.Getenv("SUPABASE_KEY")
	req.Header.Set("apikey", key)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "resolution=ignore-duplicates,return=representation")

	res, err := httpCliente.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()

	var buf bytes.Buffer
	buf.ReadFrom(res.Body)

	if res.StatusCode >= 300 {
		return false, fmt.Errorf("supabase %d: %s", res.StatusCode, buf.String())
	}

	var linhas []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &linhas); err != nil {
		return false, err
	}
	return len(linhas) == 0, nil
}

const idadeMaximaMensagemProcessada = 24 * time.Hour

// limparMensagensAntigas remove da tabela mensagens_processadas os ids
// antigos, evitando que ela cresça sem limite.
func limparMensagensAntigas() {
	for {
		time.Sleep(6 * time.Hour)

		corte := time.Now().UTC().Add(-idadeMaximaMensagemProcessada).Format(time.RFC3339)
		url := fmt.Sprintf("%s/rest/v1/mensagens_processadas?criado_em=lt.%s", os.Getenv("SUPABASE_URL"), corte)

		req, err := http.NewRequest("DELETE", url, nil)
		if err != nil {
			log.Println("erro ao montar limpeza de mensagens processadas:", err)
			continue
		}
		key := os.Getenv("SUPABASE_KEY")
		req.Header.Set("apikey", key)
		req.Header.Set("Authorization", "Bearer "+key)

		res, err := httpCliente.Do(req)
		if err != nil {
			log.Println("erro ao limpar mensagens processadas:", err)
			continue
		}
		res.Body.Close()
	}
}
