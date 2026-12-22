## Distribuição independente nandocosta

Este fork reúne correções da comunidade e adaptações próprias sobre a [Evolution GO original](https://github.com/evolution-foundation/evolution-go), preservando atribuição, avisos legais e ativação. Não é uma versão oficial da Evolution Foundation.

**A versão candidata `0.7.3-nc.3-rc.4` mantém o piloto VoIP e o Dashboard do Manager e melhora a sincronização da recepção de grupos, as respostas com citação, figurinhas e o armazenamento de mídia.** [Notas da versão](nandocosta/README.md#versão-073-nc3-rc4) · [Release no GitHub](https://github.com/oinandocosta/evolution-go/releases/tag/0.7.3-nc.3-rc.4)

```sh
docker pull nandocosta/evolution-go:0.7.3-nc.3-rc.4
```

- [Imagem versionada e demais tags no Docker Hub](https://hub.docker.com/r/nandocosta/evolution-go/tags?name=0.7.3-nc.3-rc.4).
- [Notas da distribuição e atualização da imagem](nandocosta/README.md).
- [Todas as alterações, PRs de origem, testes e limites](nandocosta/TRANSPARENCIA.md).
- [Preparação e validação ARM64](nandocosta/ARM64.md).
- [Como incorporar futuras atualizações oficiais](nandocosta/TRANSPARENCIA.md#como-incorporar-futuras-atualizações-oficiais).

Atualizar uma tag no Docker Hub não altera containers em execução. Ao aplicar uma nova imagem, preserve as configurações, bancos, volumes e credenciais existentes e confira a retomada das sessões. Os comandos e links abaixo pertencem à documentação original; para o estado e as diferenças deste fork, consulte os documentos acima.

### Chamadas de voz pelo WhatsApp

O piloto integra a biblioteca MeowCaller ao cliente Whatsmeow da instância já pareada. O discador do Manager permite ligar, atender, recusar e desligar, com áudio bidirecional, estado da chamada, contato, duração e controles de microfone. Cada instância habilitada controla uma chamada por vez, o que permite rodar chamadas em instâncias diferentes. [MeowCaller](https://github.com/purpshell/meowcaller)

Sistemas externos podem usar o discador flutuante ou montar sua própria interface JavaScript com a API de chamadas e o áudio por WebSocket. O gateway encaminha ofertas ao operador indicado pelo aplicativo integrado. [Guia do piloto](nandocosta/MEOWCALLER-PILOT.md) · [Integração e API](docs/wiki/guias-api/api-call.md) · [Discador para sistemas externos](docs/wiki/guias-api/discador-externo.md)

O discador pode gravar chamadas em WAV estéreo, com um canal por participante. Os arquivos novos expiram em 24 horas por padrão, com prazo configurável. As transcrições concluídas continuam disponíveis e identificam o operador, o contato e os tempos de cada trecho. Áudios de mensagens e gravações de chamadas podem usar Whisper local, Groq ou OpenAI com configuração por fluxo. [Gravação e transcrição de chamadas](docs/wiki/guias-api/api-call.md#gravar-e-transcrever-chamadas) · [Transcrição de áudios de mensagens](docs/wiki/guias-api/api-messages.md#transcrever-um-áudio-de-mensagem)

No Manager, o Dashboard mostra o estado das instâncias, métricas de chamadas e relatórios com exportação CSV. O API Tester e o Swagger documentam as rotas HTTP. [Dashboard e relatórios](docs/wiki/guias-api/api-dashboard.md)

### Créditos

O fork é mantido por Nando Costa. O projeto original é da Evolution Foundation e a integração de voz usa o MeowCaller, mantido por purpshell e colaboradores. A versão da biblioteca inclui as correções de relay de Pedro Bartolini. [Nando Costa](https://nandocosta.com.br) · [Evolution GO original](https://github.com/evolution-foundation/evolution-go) · [MeowCaller](https://github.com/purpshell/meowcaller) · [Correções do relay](https://github.com/purpshell/meowcaller/pull/26)

## Documentação original da Evolution Foundation

O conteúdo original abaixo foi preservado integralmente como referência e atribuição.

---

<p align="center">
  <a href="https://evolutionfoundation.com.br">
    <img src="./public/hover-evolution.png" alt="Evolution Foundation" />
  </a>
</p>

<h1 align="center">Evolution Go</h1>

<p align="center">
  High-performance WhatsApp API built in Go — part of the Evolution Foundation ecosystem.
</p>

<p align="center">
  <a href="https://github.com/evolution-foundation/evolution-go/releases/latest"><img src="https://img.shields.io/github/v/release/evolution-foundation/evolution-go?include_prereleases&label=version&color=00ffa7" alt="Latest version" /></a>
  <a href="https://opensource.org/licenses/Apache-2.0"><img src="https://img.shields.io/badge/License-Apache%202.0-blue.svg" alt="License: Apache 2.0" /></a>
  <a href="https://docs.evolutionfoundation.com.br"><img src="https://img.shields.io/badge/Docs-evolutionfoundation.com.br-00ffa7" alt="Documentation" /></a>
  <a href="https://evolutionfoundation.com.br/community"><img src="https://img.shields.io/badge/Community-Join%20us-white" alt="Community" /></a>
  <a href="https://hub.docker.com/r/evoapicloud/evolution-go"><img src="https://img.shields.io/badge/Docker-evoapicloud-blue" alt="Docker image" /></a>
</p>

<p align="center">
  <a href="https://evolutionfoundation.com.br">Website</a> &middot;
  <a href="https://docs.evolutionfoundation.com.br">Documentation</a> &middot;
  <a href="https://evolutionfoundation.com.br/community">Community</a> &middot;
  <a href="mailto:suporte@evofoundation.com.br">Support</a>
</p>


---

## About

**Evolution Go** is a high-performance WhatsApp API built in Go. Part of the Evolution Foundation ecosystem, it provides a robust, lightweight solution for WhatsApp integration using the [whatsmeow](https://github.com/tulir/whatsmeow) library.

## Part of the Evolution Foundation ecosystem

Evolution Go is one of the messaging engines maintained by Evolution Foundation. It is used as a WhatsApp provider by the [Evo CRM Community](https://github.com/evolution-foundation/evo-crm-community) and other projects in the ecosystem.

---

## Features

- **High performance** — built with Go for minimal resource usage
- **RESTful API** — clean, well-documented REST endpoints with Swagger
- **Real-time events** — WebSocket, Webhook, AMQP/RabbitMQ and NATS support
- **Media support** — images, videos, audio, documents with MinIO/S3 storage
- **Message storage** — optional PostgreSQL persistence
- **QR code pairing** — built-in QR code generation for device linking
- **License management** — built-in licensing with registration, activation, and heartbeat
- **Docker ready** — production-ready Docker configuration

---

## Quick Start

### Docker (recommended)

```bash
git clone https://github.com/evolution-foundation/evolution-go.git
cd evolution-go
make docker-build
make docker-run
```

### Local development

```bash
git clone https://github.com/evolution-foundation/evolution-go.git
cd evolution-go

# Setup, configure and run
make setup
cp .env.example .env
make dev
```

> Run `make help` to see all available commands. See [COMMANDS.md](./COMMANDS.md) for detailed workflows.

---

## Configuration

Create a `.env` file:

```env
# Server
SERVER_PORT=8080
CLIENT_NAME=evolution

# Security
GLOBAL_API_KEY=your-secure-api-key-here

# Database
POSTGRES_AUTH_DB=postgresql://postgres:password@localhost:5432/evogo_auth?sslmode=disable
POSTGRES_USERS_DB=postgresql://postgres:password@localhost:5432/evogo_users?sslmode=disable
DATABASE_SAVE_MESSAGES=false

# Logging
WADEBUG=DEBUG
LOGTYPE=console

# Optional
# AMQP_URL=amqp://guest:guest@localhost:5672/
# NATS_URL=nats://localhost:4222
# WEBHOOK_URL=https://your-webhook-url.com/webhook
# MINIO_ENABLED=true
# MINIO_ENDPOINT=localhost:9000
# MINIO_ACCESS_KEY=minioadmin
# MINIO_SECRET_KEY=minioadmin
```

| Variable | Description | Default |
|---|---|---|
| `SERVER_PORT` | Server port | `8080` |
| `CLIENT_NAME` | Client identifier | `evolution` |
| `GLOBAL_API_KEY` | API authentication key | **Required** |
| `DATABASE_SAVE_MESSAGES` | Enable message storage | `false` |
| `WADEBUG` | WhatsApp debug level | `INFO` |

---

## License Activation

Evolution Go requires a license to operate. On first run:

1. Start the server — API endpoints return `503` until activated
2. Open the **Manager** at `http://localhost:8080/manager/login`
3. Enter your API URL and `GLOBAL_API_KEY`
4. Complete the license registration flow
5. Once activated, the API is fully operational

The license status persists in the database (`runtime_configs` table). Heartbeats are sent periodically to maintain activation.

---

## API Documentation

Swagger UI available at:

```
http://localhost:8080/swagger/index.html
```

### Key Endpoints

| Method | Endpoint | Description |
|---|---|---|
| `POST` | `/instance/create` | Create WhatsApp instance |
| `GET` | `/instance/{name}/qrcode` | Get QR code for pairing |
| `POST` | `/message/sendText` | Send text message |
| `POST` | `/message/sendMedia` | Send media message |
| `GET` | `/instance/{name}/status` | Get instance status |
| `DELETE` | `/instance/{name}` | Delete instance |

---

## Project Structure

```
evolution-go/
├── cmd/evolution-go/     # Application entry point
├── pkg/
│   ├── core/            # License management & middleware
│   ├── instance/        # Instance management
│   ├── message/         # Message handling
│   ├── sendMessage/     # Message sending
│   ├── routes/          # HTTP routes
│   ├── middleware/      # Auth & validation middleware
│   ├── config/          # Configuration
│   ├── events/          # Event producers (AMQP, NATS, Webhook, WS)
│   └── storage/         # Media storage (MinIO)
├── docs/                # Swagger documentation
├── Dockerfile
├── Makefile
└── VERSION
```

---

## Tech Stack

| Component | Technology |
|---|---|
| Language | Go 1.24+ |
| HTTP framework | Gin |
| WhatsApp | [whatsmeow](https://github.com/tulir/whatsmeow) |
| Database | PostgreSQL |
| ORM | GORM |
| Message queue | RabbitMQ, NATS |
| Object storage | MinIO/S3 |
| Documentation | Swagger/OpenAPI |
| Container | Docker |

---

## Documentation

| Resource | Link |
|---|---|
| Website | [evolutionfoundation.com.br](https://evolutionfoundation.com.br) |
| Documentation | [docs.evolutionfoundation.com.br](https://docs.evolutionfoundation.com.br) |
| Community | [evolutionfoundation.com.br/community](https://evolutionfoundation.com.br/community) |
| Docker Hub | [evoapicloud/evolution-go](https://hub.docker.com/r/evoapicloud/evolution-go) |
| Changelog | [CHANGELOG.md](./CHANGELOG.md) |
| Contributing | [CONTRIBUTING.md](./CONTRIBUTING.md) |
| Security | [SECURITY.md](./SECURITY.md) |

---

## Hosting

Deploy Evolution Go with optimized infrastructure through our HostGator partnership:

[**Evolution Go VPS — HostGator**](https://evolution-api.com/vps-evolution-go)

---

## Telemetry

Evolution Go collects anonymous telemetry data (routes used, API version) to help improve the service. **No sensitive or personal data is collected.**

---

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](./CONTRIBUTING.md) for guidelines on how to submit issues, propose features, and open pull requests.

Join our [community](https://evolutionfoundation.com.br/community) to discuss ideas and collaborate.

---

## Security

For security issues, **do not open a public issue**. Email **suporte@evofoundation.com.br** or use GitHub's private vulnerability reporting. See [SECURITY.md](./SECURITY.md) for details.

---

## Acknowledgments

- [whatsmeow](https://github.com/tulir/whatsmeow) by [Tulir Asokan](https://github.com/tulir) — WhatsApp protocol library
- [Evolution API](https://github.com/evolution-foundation/evolution-api) — Node.js sister project

---

## License

Evolution Go is licensed under the Apache License 2.0, with additional brand-protection conditions (LOGO/copyright preservation and Usage Notification requirement). See [LICENSE](./LICENSE) for full details.

For licensing inquiries, contact **suporte@evofoundation.com.br**.

## Trademarks

"Evolution Foundation", "Evolution" and "Evolution Go" are trademarks of Evolution Foundation. See [TRADEMARKS.md](./TRADEMARKS.md) for the brand assets policy.

Third-party attributions are documented in [NOTICE](./NOTICE).

---

<p align="center">
  Made by <a href="https://evolutionfoundation.com.br">Evolution Foundation</a> · © 2026
</p>
