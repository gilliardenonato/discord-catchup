// Command listener connects to the local Discord Desktop client over its
// IPC socket, authorizes with the messages.read RPC scope, groups mentions
// into conversations, and persists them to SQLite. It also exposes the
// same read-side API (--hours/--conversation/--settings) that the Wails UI
// binds to, as a CLI, for testing the shared internal/catchup package
// without a GUI.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"discord-catchup/internal/catchup"
)

const dbPath = catchup.DefaultDBPath

func main() {
	hours := flag.Int("hours", 0, "lista menções das últimas N horas em vez de conectar ao Discord")
	conversationID := flag.Int64("conversation", 0, "mostra o detalhe de uma conversa específica pelo ID")
	showSettings := flag.Bool("settings", false, "mostra a configuração atual (equivalente a GetSettings)")
	flag.Parse()
	catchup.LoadDotEnv(".env")

	var err error
	switch {
	case *showSettings:
		err = runShowSettings()
	case *conversationID > 0:
		err = runShowConversation(*conversationID)
	case *hours > 0:
		err = runCatchup(*hours)
	default:
		err = run()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nFATAL: %v\n", err)
		os.Exit(1)
	}
}

// runCatchup is a thin CLI presentation over CatchupService.GetCatchup:
// every bit of actual business logic (filtering, caching, calling the AI)
// lives in the service, so the same call works identically bound into the
// Wails/React UI.
func runCatchup(hours int) error {
	db, err := catchup.OpenDB(dbPath)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", dbPath, err)
	}
	defer db.Close()

	items, err := catchup.NewCatchupService(db, dbPath).GetCatchup(hours)
	if err != nil {
		return err
	}

	fmt.Printf("Menções das últimas %d horas:\n\n", hours)
	if len(items) == 0 {
		fmt.Println("(nenhuma)")
		return nil
	}
	for i, item := range items {
		fmt.Printf("%d. %s / %s\n", i+1, item.Server, item.Channel)
		if item.Error != "" {
			fmt.Printf("   (%s)\n\n", item.Error)
			continue
		}

		action := item.Action
		if action == "" {
			action = "-"
		}
		cacheTag := ""
		if item.Cached {
			cacheTag = " (cache)"
		}
		fmt.Printf("   %s [%s] (prioridade %s)%s\n", item.Title, item.Status, item.Priority, cacheTag)
		fmt.Printf("   %s\n", item.Summary)
		fmt.Printf("   Ação: %s\n\n", action)
	}
	return nil
}

func runShowConversation(id int64) error {
	db, err := catchup.OpenDB(dbPath)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", dbPath, err)
	}
	defer db.Close()

	detail, err := catchup.NewCatchupService(db, dbPath).GetConversation(id)
	if err != nil {
		return err
	}

	fmt.Printf("Conversa #%d\n\n", detail.ConversationID)
	fmt.Printf("Servidor: %s\n", detail.Server)
	fmt.Printf("Canal: %s\n", detail.Channel)
	fmt.Printf("Aberta: %s\n", detail.Opened.Format(time.RFC1123))
	fmt.Printf("Fechada: %s\n\n", detail.Closed.Format(time.RFC1123))

	fmt.Printf("Transcript completo (%d mensagens):\n\n", len(detail.Messages))
	for _, msg := range detail.Messages {
		fmt.Printf("%s: %s\n", msg.Author, msg.Content)
	}

	fmt.Printf("\nContexto filtrado (%d mensagens):\n\n", len(detail.FilteredMessages))
	for _, msg := range detail.FilteredMessages {
		fmt.Printf("%s: %s\n", msg.Author, msg.Content)
	}

	if detail.Summary != nil {
		fmt.Printf("\nResumo em cache: %s [%s]\n", detail.Summary.Title, detail.Summary.Status)
	} else {
		fmt.Println("\n(sem resumo em cache ainda — rode --hours pra gerar um)")
	}
	return nil
}

func runShowSettings() error {
	db, err := catchup.OpenDB(dbPath)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", dbPath, err)
	}
	defer db.Close()

	settings := catchup.NewCatchupService(db, dbPath).GetSettings()
	fmt.Printf("Inatividade: %ds\n", settings.InactivitySeconds)
	fmt.Printf("Janela de merge: %ds\n", settings.MergeWindowSeconds)
	fmt.Printf("Ollama host: %s\n", settings.OllamaHost)
	fmt.Printf("Ollama model: %s\n", settings.OllamaModel)
	fmt.Printf("Banco: %s\n", settings.DBPath)
	return nil
}

func run() error {
	clientID, clientSecret, redirectURI, err := catchup.DiscordCredentialsFromEnv()
	if err != nil {
		return err
	}

	fmt.Println("Discord Catchup")
	fmt.Println()

	db, err := catchup.OpenDB(dbPath)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", dbPath, err)
	}
	defer db.Close()

	conn, err := catchup.DialDiscordIPC()
	if err != nil {
		return fmt.Errorf("Discord não encontrado: %w", err)
	}
	defer conn.Close()
	fmt.Println("✓ Discord encontrado")

	client := catchup.NewClient(conn)
	ready, err := client.Handshake(clientID)
	if err != nil {
		return fmt.Errorf("handshake RPC falhou: %w", err)
	}
	fmt.Println("✓ RPC conectado")
	if data, ok := ready["data"].(map[string]any); ok {
		if v, ok := data["v"]; ok {
			fmt.Printf("  protocol version: %v\n", v)
		}
	}

	fmt.Println()
	fmt.Println("Solicitando autorização (identify, rpc, messages.read)...")
	fmt.Println("Se o Discord Desktop não mostrar um popup de autorização,")
	fmt.Println("confirme que sua conta está na lista de App Testers da aplicação.")

	authResp, err := client.Command("AUTHORIZE", map[string]any{
		"client_id": clientID,
		"scopes":    []string{"identify", "rpc", "messages.read"},
	}, "")
	if err != nil {
		return fmt.Errorf("AUTHORIZE falhou (documente este erro exato antes de tentar outra estratégia): %w", err)
	}
	authData, _ := authResp["data"].(map[string]any)
	code, _ := authData["code"].(string)
	if code == "" {
		return fmt.Errorf("AUTHORIZE não retornou code: %+v", authResp)
	}
	fmt.Println("✓ Usuário autorizou o app")

	token, err := catchup.ExchangeCodeForToken(clientID, clientSecret, redirectURI, code)
	if err != nil {
		return fmt.Errorf("troca do code por access_token falhou: %w", err)
	}
	fmt.Println("✓ access_token obtido")

	authenticateResp, err := client.Command("AUTHENTICATE", map[string]any{
		"access_token": token.AccessToken,
	}, "")
	if err != nil {
		return fmt.Errorf("AUTHENTICATE falhou: %w", err)
	}
	authenticateData, _ := authenticateResp["data"].(map[string]any)
	user, _ := authenticateData["user"].(map[string]any)
	myUserID, _ := user["id"].(string)
	myUsername, _ := user["username"].(string)
	if myUserID == "" {
		return fmt.Errorf("AUTHENTICATE não retornou user.id: %+v", authenticateResp)
	}
	if scopes, ok := authenticateData["scopes"].([]any); ok {
		fmt.Printf("  scopes concedidos: %v\n", scopes)
	}

	fmt.Println()
	fmt.Printf("Usuário: %s (id %s)\n", myUsername, myUserID)

	guildsResp, err := client.Command("GET_GUILDS", map[string]any{}, "")
	if err != nil {
		return fmt.Errorf("GET_GUILDS falhou: %w", err)
	}
	guildsData, _ := guildsResp["data"].(map[string]any)
	guilds, _ := guildsData["guilds"].([]any)
	fmt.Printf("Servidores encontrados: %d\n\n", len(guilds))
	for i, g := range guilds {
		gm, _ := g.(map[string]any)
		fmt.Printf("  [%d] %v (id %v)\n", i, gm["name"], gm["id"])
	}
	if len(guilds) == 0 {
		return fmt.Errorf("nenhum servidor retornado — sem servidores em comum com o client_id ou escopo insuficiente")
	}

	guildIdx := promptInt(fmt.Sprintf("\nEscolha um servidor [0-%d]: ", len(guilds)-1), len(guilds))
	chosenGuild, _ := guilds[guildIdx].(map[string]any)
	guildID, _ := chosenGuild["id"].(string)

	channelsResp, err := client.Command("GET_CHANNELS", map[string]any{
		"guild_id": guildID,
	}, "")
	if err != nil {
		return fmt.Errorf("GET_CHANNELS falhou: %w", err)
	}
	channelsData, _ := channelsResp["data"].(map[string]any)
	channels, _ := channelsData["channels"].([]any)
	fmt.Printf("\nCanais em %v:\n\n", chosenGuild["name"])
	// type 0 == GUILD_TEXT
	var textChannels []map[string]any
	for _, c := range channels {
		cm, _ := c.(map[string]any)
		if t, _ := cm["type"].(float64); t == 0 {
			textChannels = append(textChannels, cm)
		}
	}
	for i, cm := range textChannels {
		fmt.Printf("  [%d] #%v (id %v)\n", i, cm["name"], cm["id"])
	}
	if len(textChannels) == 0 {
		return fmt.Errorf("nenhum canal de texto retornado para este servidor")
	}

	channelIdx := promptInt(fmt.Sprintf("\nEscolha um canal [0-%d]: ", len(textChannels)-1), len(textChannels))
	chosenChannel := textChannels[channelIdx]
	channelID, _ := chosenChannel["id"].(string)

	_, err = client.Command("SUBSCRIBE", map[string]any{
		"channel_id": channelID,
	}, "MESSAGE_CREATE")
	if err != nil {
		return fmt.Errorf("SUBSCRIBE MESSAGE_CREATE falhou (documente este erro exato): %w", err)
	}
	fmt.Printf("\n✓ Inscrito em MESSAGE_CREATE de #%v\n", chosenChannel["name"])

	inactivity := catchup.InactivityFromEnv()
	mergeWindow := catchup.MergeWindowFromEnv()
	fmt.Printf("Conversas fecham após %s sem atividade.\n", inactivity)
	fmt.Printf("Uma nova menção em até %s do fechamento reabre a mesma conversa.\n", mergeWindow)
	fmt.Println("\nEscutando mensagens... (Ctrl+C para sair)")

	monitor := catchup.NewChannelMonitor(guildName(chosenGuild), channelName(chosenChannel), guildID, channelID, myUserID, inactivity, mergeWindow, false)
	monitor.OnClose = func(conv *catchup.Conversation) {
		if err := catchup.SaveConversation(db, conv); err != nil {
			fmt.Fprintf(os.Stderr, "erro salvando conversa em %s: %v\n", dbPath, err)
			return
		}
		fmt.Printf("(conversa salva em %s)\n", dbPath)
	}

	for {
		evt, err := client.ReadDispatch()
		if err != nil {
			return fmt.Errorf("erro lendo eventos: %w", err)
		}
		if evtName, _ := evt["evt"].(string); evtName != "MESSAGE_CREATE" {
			continue
		}
		msg, ok := catchup.ParseMessage(evt)
		if !ok {
			continue
		}
		fmt.Printf("[%s] %s: %s\n", channelName(chosenChannel), msg.Author, msg.Content)
		monitor.HandleMessage(msg)
	}
}

func guildName(g map[string]any) string {
	name, _ := g["name"].(string)
	return name
}

func channelName(c map[string]any) string {
	name, _ := c["name"].(string)
	return "#" + name
}

func promptInt(label string, count int) int {
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print(label)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		n, err := strconv.Atoi(line)
		if err == nil && n >= 0 && n < count {
			return n
		}
		fmt.Println("valor inválido, tente novamente")
	}
}
