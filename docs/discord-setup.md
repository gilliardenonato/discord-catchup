# Setup no Discord Developer Portal

Este projeto é self-hosted: cada pessoa que rodar precisa criar sua própria
Discord Application. Não existe app compartilhada nem processo de aprovação
pública neste momento.

## 1. Criar a aplicação

1. Acesse https://discord.com/developers/applications
2. "New Application" → dê um nome (ex: `catchup-<seu-nome>`)
3. Anote o **Application ID**: é o seu `DISCORD_CLIENT_ID`

## 2. Pegar o client secret

1. Na aba **OAuth2** → **General**
2. Em "Client Secret", clique em "Reset Secret" (ou copie se já existir)
3. Esse valor é o seu `DISCORD_CLIENT_SECRET`: nunca commite isso

## 3. Registrar um redirect URI

Ainda em **OAuth2** → **General** → **Redirects**, adicione:

```
http://localhost/callback
```

Nada precisa estar escutando nessa URL: o `code` da autorização volta pelo
próprio socket IPC, não por HTTP redirect. Mas o valor precisa **bater
exatamente** com o que a Discord Application tem registrado, porque a troca
do code por access_token (`POST /oauth2/token`) valida isso.

Use o mesmo valor em `DISCORD_REDIRECT_URI` no seu `.env`.

## 4. App Testers: não se aplica ao dono da aplicação

O escopo `rpc` (necessário para `messages.read` via IPC local) é restrito a
aplicações aprovadas **ou** a contas na lista de App Testers, enquanto a app
não é aprovada.

O Discord bloqueia se adicionar como tester da própria aplicação ("You
cannot invite yourself to the application whitelist"), porque **o dono/
desenvolvedor da app já tem acesso implícito**, sem precisar entrar na
whitelist. Essa lista existe pra convidar outras contas a testar sua app,
não pra você mesmo.

Como este projeto é self-hosted (cada pessoa cria e roda a própria
aplicação, logada com a própria conta), esse passo normalmente não precisa
de nenhuma ação: rode direto e veja se `AUTHORIZE` funciona.

Só volte pra cá e cadastre alguém em **App Testers** se for testar com uma
conta diferente da que criou a aplicação. Se mesmo sendo o dono da app
`AUTHORIZE`/`messages.read` falhar, documente o erro exato: pode ser uma
restrição atual do Discord que a documentação não deixa clara.

## 5. Preencher o .env

```
cp .env.example .env
```

Preencha `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `DISCORD_REDIRECT_URI`.

## 6. Rodar

Com o Discord Desktop aberto e logado, veja o [Quick start do README](../README.md#quick-start)
para instalar dependências e rodar o app (`wails dev`), ou teste só a
lógica de leitura por CLI:

```
go run ./cmd/listener --hours 24
```
