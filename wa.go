package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

var httpCliente = &http.Client{Timeout: 30 * time.Second}

// waClient é setado pelo main.go depois de conectar ao WhatsApp.
var waClient *whatsmeow.Client

// jidDoTelefone aceita tanto um número puro (ex: admins vindos do ADMIN_PHONES,
// que viram user@s.whatsapp.net) quanto um JID completo já identificado na
// mensagem recebida (ex: user@lid, do novo sistema de identidade da Meta).
// Responder sempre pro mesmo tipo de JID que a mensagem chegou evita erro de
// roteamento ("no LID found for ... from server").
func jidDoTelefone(phone string) (types.JID, error) {
	if strings.Contains(phone, "@") {
		return types.ParseJID(phone)
	}
	return types.NewJID(phone, types.DefaultUserServer), nil
}

const timeoutEnvio = 15 * time.Second
const tentativasEnvio = 3

func enviar(jid types.JID, msg *waE2E.Message) error {
	var erro error
	for tentativa := 1; tentativa <= tentativasEnvio; tentativa++ {
		ctx, cancel := context.WithTimeout(context.Background(), timeoutEnvio)
		_, err := waClient.SendMessage(ctx, jid, msg)
		cancel()
		if err == nil {
			return nil
		}
		erro = err
		log.Printf("tentativa %d/%d falhou ao enviar mensagem para %s: %v", tentativa, tentativasEnvio, jid, err)
		if tentativa < tentativasEnvio {
			time.Sleep(time.Duration(tentativa) * 500 * time.Millisecond)
		}
	}
	return erro
}

func sendText(to, body string) error {
	jid, err := jidDoTelefone(to)
	if err != nil {
		log.Printf("erro ao resolver destino %s: %v", to, err)
		return err
	}
	if err := enviar(jid, &waE2E.Message{Conversation: proto.String(body)}); err != nil {
		log.Printf("erro ao enviar texto para %s: %v", to, err)
		return err
	}
	return nil
}

type botao struct {
	id     string
	titulo string
}

// sendButtons envia botões nativos via NativeFlowMessage (quick_reply).
// Esse recurso não é garantido em todas as versões do app do WhatsApp,
// diferente da Cloud API onde é suportado oficialmente.
func sendButtons(to, body string, botoes []botao) error {
	var flowBotoes []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton
	for _, b := range botoes {
		params, err := json.Marshal(map[string]string{
			"display_text": b.titulo,
			"id":           b.id,
		})
		if err != nil {
			return err
		}
		flowBotoes = append(flowBotoes, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
			Name:             proto.String("quick_reply"),
			ButtonParamsJSON: proto.String(string(params)),
		})
	}

	jid, err := jidDoTelefone(to)
	if err != nil {
		log.Printf("erro ao resolver destino %s: %v", to, err)
		return err
	}
	err = enviar(jid, &waE2E.Message{
		InteractiveMessage: &waE2E.InteractiveMessage{
			Body: &waE2E.InteractiveMessage_Body{Text: proto.String(body)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
					Buttons: flowBotoes,
				},
			},
		},
	})
	if err != nil {
		log.Printf("erro ao enviar botões para %s: %v", to, err)
	}
	return err
}

type linhaLista struct {
	id     string
	titulo string
}

// sendList envia uma lista nativa via NativeFlowMessage (single_select).
// Mesma ressalva de compatibilidade do sendButtons se aplica aqui.
func sendList(to, body, botaoTitulo string, linhas []linhaLista) error {
	var rows []map[string]string
	for _, l := range linhas {
		rows = append(rows, map[string]string{"title": l.titulo, "id": l.id})
	}
	params, err := json.Marshal(map[string]any{
		"title": botaoTitulo,
		"sections": []map[string]any{
			{"title": "Opções", "rows": rows},
		},
	})
	if err != nil {
		return err
	}

	jid, err := jidDoTelefone(to)
	if err != nil {
		log.Printf("erro ao resolver destino %s: %v", to, err)
		return err
	}
	err = enviar(jid, &waE2E.Message{
		InteractiveMessage: &waE2E.InteractiveMessage{
			Body: &waE2E.InteractiveMessage_Body{Text: proto.String(body)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
					Buttons: []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{{
						Name:             proto.String("single_select"),
						ButtonParamsJSON: proto.String(string(params)),
					}},
				},
			},
		},
	})
	if err != nil {
		log.Printf("erro ao enviar lista para %s: %v", to, err)
	}
	return err
}

// respostaInterativa extrai o id escolhido de uma resposta a botão/lista.
// Tenta o formato nativo (NativeFlowMessage) e cai para os formatos legados
// (ButtonsResponseMessage/ListResponseMessage) que alguns clientes ainda enviam.
func respostaInterativa(m *waE2E.Message) string {
	if nfr := m.GetInteractiveResponseMessage().GetNativeFlowResponseMessage(); nfr != nil {
		var params struct {
			Id string `json:"id"`
		}
		if err := json.Unmarshal([]byte(nfr.GetParamsJSON()), &params); err == nil && params.Id != "" {
			return params.Id
		}
	}
	if id := m.GetButtonsResponseMessage().GetSelectedButtonID(); id != "" {
		return id
	}
	if id := m.GetListResponseMessage().GetSingleSelectReply().GetSelectedRowID(); id != "" {
		return id
	}
	return ""
}
