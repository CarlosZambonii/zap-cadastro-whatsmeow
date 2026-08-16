package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite"
)

// remetentePermitido restringe quem pode falar com o bot enquanto ele está
// pareado com um número pessoal: sem esse filtro, o bot responde a QUALQUER
// mensagem recebida nesse WhatsApp, não só às de teste.
// Vazio = sem restrição (uso em produção, com número dedicado).
var remetentePermitido = strings.TrimPrefix(strings.TrimSpace(os.Getenv("REMETENTE_PERMITIDO")), "+")

func main() {
	carregarEstados()
	go limparEstadosAbandonados()
	go limparMensagensAntigas()

	ctx := context.Background()
	dbLog := waLog.Stdout("Database", "INFO", true)
	caminhoSessao := os.Getenv("SESSAO_DB_PATH")
	if caminhoSessao == "" {
		caminhoSessao = "sessao.db"
	}
	container, err := sqlstore.New(ctx, "sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)", caminhoSessao), dbLog)
	if err != nil {
		log.Fatalln("erro ao abrir armazenamento de sessão:", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		log.Fatalln("erro ao carregar dispositivo:", err)
	}

	clientLog := waLog.Stdout("Client", "INFO", true)
	waClient = whatsmeow.NewClient(deviceStore, clientLog)
	waClient.AddEventHandler(aoReceberEvento)

	if waClient.Store.ID == nil {
		qrChan, _ := waClient.GetQRChannel(ctx)
		if err := waClient.Connect(); err != nil {
			log.Fatalln("erro ao conectar:", err)
		}
		for evt := range qrChan {
			if evt.Event == "code" {
				log.Println("escaneie o QR code abaixo com o WhatsApp (Aparelhos conectados):")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
			} else {
				log.Println("pareamento:", evt.Event)
			}
		}
	} else {
		if err := waClient.Connect(); err != nil {
			log.Fatalln("erro ao conectar:", err)
		}
	}
	defer waClient.Disconnect()

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	log.Println("conectado, servindo /health na porta", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func aoReceberEvento(rawEvt any) {
	evt, ok := rawEvt.(*events.Message)
	if !ok || evt.Info.IsFromMe {
		return
	}

	if evt.Info.IsGroup {
		log.Printf("[grupo %s] %s: %s", evt.Info.Chat, evt.Info.PushName, textoDaMensagem(evt.Message))
		return
	}

	// O WhatsApp pode identificar o remetente por um LID opaco (SenderAlt)
	// em vez do número de telefone (Sender), dependendo do modo de
	// endereçamento da conversa — por isso comparamos os dois.
	if remetentePermitido != "" && evt.Info.Sender.User != remetentePermitido && evt.Info.SenderAlt.User != remetentePermitido {
		log.Printf("[ignorado] mensagem de %s (alt: %s) fora da lista de teste", evt.Info.Sender, evt.Info.SenderAlt)
		return
	}

	duplicada, err := mensagemJaProcessada(evt.Info.ID)
	if err != nil {
		log.Println("erro ao verificar mensagem duplicada:", err)
	}
	if duplicada {
		return
	}

	phone := numeroDoRemetente(evt.Info)
	texto := textoDaMensagem(evt.Message)
	log.Printf("[msg de %s] tipo=%s texto=%q", phone, evt.Info.Type, texto)
	replyID := respostaInterativa(evt.Message)
	// roda em goroutine própria: o whatsmeow despacha eventos numa fila única,
	// então processar aqui de forma síncrona travaria a recepção de qualquer
	// outra mensagem (de qualquer conversa) enquanto essa não terminasse.
	go processarMensagemSeguro(context.Background(), phone, texto, replyID)
}

// numeroDoRemetente prefere o JID baseado em número de telefone: quando a
// conversa é endereçada por LID (identidade opaca), Sender vem como
// user@lid e SenderAlt traz o número de telefone equivalente. Sem isso,
// o "phone" salvo no estado e no Supabase seria um id inútil pra contato.
func numeroDoRemetente(info types.MessageInfo) string {
	if info.Sender.Server == types.DefaultUserServer {
		return info.Sender.String()
	}
	if info.SenderAlt.Server == types.DefaultUserServer {
		return info.SenderAlt.String()
	}
	return info.Sender.String()
}

func textoDaMensagem(m *waE2E.Message) string {
	if c := m.GetConversation(); c != "" {
		return c
	}
	return m.GetExtendedTextMessage().GetText()
}

func processarMensagemSeguro(ctx context.Context, phone, texto, replyID string) {
	trava := travaDoTelefone(phone)
	trava.Lock()
	defer trava.Unlock()

	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic ao processar mensagem de %s: %v\n%s", phone, r, debug.Stack())
		}
	}()
	processarMensagem(ctx, phone, texto, replyID)
}
