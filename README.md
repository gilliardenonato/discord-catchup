# Discord Catchup

Aplicativo de desktop **pessoal e self-hosted** que monitora as menções que
você recebe no Discord e te mostra, com resumo por IA local, o que você
perdeu. Sem instalar bot em nenhum servidor, sem self-bot e sem pagar por
API de IA.

> Projeto pessoal, feito pra resolver um problema real: acompanhar vários
> servidores/canais do Discord sem precisar ler tudo do zero toda vez.

## Por que esse projeto existe

- **Sem bot instalado nos servidores**: usa o próprio cliente Discord
  Desktop (RPC/IPC local) com o escopo OAuth2 `messages.read`, então não
  depende de permissão de admin em nenhum servidor.
- **Sem self-bot**: nunca automatiza a conta de usuário do Discord (o que
  viola os termos de serviço), só lê o que o RPC já expõe de forma
  legítima.
- **Sem custo recorrente**: a IA roda localmente via [Ollama](https://ollama.com),
  não existe chamada paga de API.
- **Não guarda tudo pra sempre**: o app agrupa mensagens em "conversas" (por
  inatividade/merge) e resume com IA; a ideia é reter só o necessário para
  o catchup, não um histórico completo do Discord.
- **Vai direto ao ponto**: tudo que dá pra resolver com uma regra simples em
  Go (agrupar por tempo, filtrar linhas de baixo sinal como "kkk"/"blz") é
  resolvido em Go. A IA entra só onde realmente precisa entender contexto e
  resumir.

## Funcionalidades

- Seleção de quais servidores/canais monitorar em segundo plano
- Agrupamento automático de mensagens em conversas (janela de inatividade e
  merge configuráveis)
- Filtro de contexto que descarta linhas de baixo sinal (risadas,
  confirmações curtas etc.) antes de mandar pra IA, e permite adicionar
  suas próprias frases customizadas
- Resumo de cada conversa por um modelo local via Ollama, com cache por
  hash de conteúdo (só resume de novo se o conteúdo mudou)
- Marcação manual de "resolvido" por conversa, independente do que a IA
  concluiu
- Modal de detalhe: resumo, contexto filtrado e transcript completo de
  qualquer conversa
- Link direto pra mensagem original no Discord (abre o app desktop)
- Notificação nativa do Windows quando uma conversa precisa de você, com
  clique abrindo direto o detalhe dela
- Períodos rápidos (2h/6h/12h/24h/48h/7 dias/30 dias) **e** um seletor de
  intervalo de datas personalizado
- Filtro por status (pendente/resolvido) e busca por texto
- Configuração por canal (ignorar bots, inatividade/merge individual) além
  da global
- Retenção de histórico configurável (desativada por padrão) + indicador
  de uso de banco/memória
- Tema claro/escuro
- Bandeja do sistema (pausar/retomar monitoramento, abrir, sair) e
  inicialização automática com o Windows
- Onboarding que instala o Ollama e baixa o modelo automaticamente, se
  ainda não estiverem presentes

## Tecnologias

| Camada             | Tecnologia                                                                 |
|--------------------|------------------------------------------------------------------------------|
| Backend            | Go, [Wails v2](https://wails.io/) (bindings desktop Go/React)                |
| Banco de dados     | SQLite via [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) (puro Go, sem cgo) |
| IA local           | [Ollama](https://ollama.com) (modelo padrão configurável)                    |
| Frontend           | React + TypeScript + Vite + Tailwind CSS                                     |
| Bandeja/tray       | [getlantern/systray](https://github.com/getlantern/systray)                  |
| Integração Discord | RPC/IPC local do Discord Desktop (OAuth2, escopos `rpc` + `messages.read`)   |

## Arquitetura, em poucas palavras

```
main.go / app.go   entrada Wails (desktop) + bindings expostos ao frontend
cmd/listener/      mesma lógica de leitura, em CLI, útil pra testar sem GUI
cmd/seedfake/      ferramenta de dev: popula dados falsos pra validar filtros
internal/catchup/  toda a lógica de negócio (RPC, agrupamento, filtro, IA, SQLite)
frontend/          React + TypeScript (interface Wails)
docs/              guias (ex: como criar sua própria Discord Application)
```

`internal/catchup` é a fronteira de serviço: tanto o app desktop (Wails)
quanto o `cmd/listener` (CLI) usam exatamente a mesma lógica, sem duplicação.

## Quick start

### Pré-requisitos

- Go, Node.js e o [Wails CLI](https://wails.io/docs/gettingstarted/installation)
  instalados
- Discord Desktop instalado e logado (a leitura depende do IPC local dele)

### 1. Criar sua Discord Application (pega as chaves)

Não existe app compartilhada: cada pessoa que roda o projeto cria a sua
própria aplicação no Discord, gratuita e em minutos.

1. Acesse [discord.com/developers/applications](https://discord.com/developers/applications)
   e clique em "New Application"
2. Na página da aplicação, anote o **Application ID**: é o seu
   `DISCORD_CLIENT_ID`
3. Vá em **OAuth2 > General**, clique em "Reset Secret" e copie o valor: é
   o seu `DISCORD_CLIENT_SECRET`
4. Ainda em **OAuth2 > General > Redirects**, adicione `http://localhost/callback`
   (nada precisa estar escutando essa URL, ela só precisa bater com o que
   fica salvo em `DISCORD_REDIRECT_URI`)

Detalhes extras (por exemplo, como funciona o App Testers) estão em
[docs/discord-setup.md](docs/discord-setup.md).

### 2. Configurar o .env

```
cp .env.example .env
```

Preencha `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET` e
`DISCORD_REDIRECT_URI` com os valores do passo anterior.

### 3. Instalar dependências e rodar

```
cd frontend && npm install && cd ..
wails dev
```

O primeiro run gera os bindings TypeScript (`frontend/wailsjs/`)
automaticamente; eles não ficam versionados no repositório.

Sem interface gráfica, dá pra testar a lógica pura por CLI:

```
go run ./cmd/listener --hours 24
```

### 4. Instalar de verdade (bandeja, autostart), opcional

`wails dev` abre uma janela solta, sem ícone na bandeja nem instalador. Pra
ter a experiência completa (bandeja do sistema, iniciar com o Windows),
precisa do [NSIS](https://nsis.sourceforge.io/) instalado (o `makensis` no
PATH):

```
wails build -nsis -installscope user
```

Isso gera um instalador em `build/bin/`. Rode-o, e depois copie seu `.env`
pra pasta de instalação (`%LOCALAPPDATA%\Programs\Discord Catchup\.env`) —
ele não é copiado automaticamente, por conter suas credenciais.

## Screenshots

| | |
|---|---|
| ![Tela principal](docs/screenshots/main-screen.png) Tela principal, cards agrupados por servidor | ![Detalhe da conversa](docs/screenshots/conversation-detail.png) Detalhe da conversa (resumo, contexto e transcript) |
| ![Configurações](docs/screenshots/settings-dark.png) Configurações | ![Seleção de canais](docs/screenshots/channel-picker.png) Seleção de canais, com ajuste individual por canal |
| ![Onboarding de IA](docs/screenshots/onboarding.png) Onboarding: instala o Ollama e o modelo automaticamente | ![Progresso do download](docs/screenshots/onboarding-progress.png) Progresso do download durante o onboarding |
| ![Período](docs/screenshots/period-dropdown.png) Períodos rápidos | ![Personalizado](docs/screenshots/custom-range.png) Intervalo de datas personalizado |
| ![Busca e filtro](docs/screenshots/search-filter.png) Busca por texto + filtro de status | ![Marcado manualmente](docs/screenshots/resolved-manual.png) Override manual de status |
| ![Tema claro](docs/screenshots/settings-light-theme.png) Tema claro | ![Notificação](docs/screenshots/notification.png) Notificação nativa do Windows |

## Licença

[MIT](LICENSE)
