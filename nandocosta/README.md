# Evolution GO do nandocosta

## Piloto VoIP e dashboard

No menu do Manager, **Documentação** abre o guia VoIP. O **API Tester** permite consultar as rotas HTTP. O piloto oferece chamadas individuais de voz com o WhatsApp e sessões independentes por instância. O Dashboard reúne a situação das instâncias, o histórico e a exportação CSV. [Guia do piloto](MEOWCALLER-PILOT.md) · [API de chamadas](../docs/wiki/guias-api/api-call.md) · [Dashboard](../docs/wiki/guias-api/api-dashboard.md)

## Versão 0.7.3-nc.3-rc.4

A candidata preserva os recursos da RC.3 e inclui melhorias homologadas na operação de grupos, nas respostas a mensagens e no armazenamento de mídia.

- Configurações avançadas sincronizadas com o cliente conectado. A resposta inclui `ignoreGroupsRuntimeApplied`, que indica se o valor persistido já está aplicado.
- Eventos de edição e exclusão com alvo identificável podem reconciliar mensagens previamente recebidas mesmo após suspender a recepção de grupos. O webhook informa `data.groupReceptionIgnored=true`.
- Webhooks comuns de mensagens de grupo incluem os metadados e a contagem de participantes. As consultas de grupos continuam retornando os participantes completos.
- Respostas de texto e mídia aceitam uma prévia limitada da mensagem citada, inclusive em upload multipart. Os webhooks incluem os dados de citação disponíveis.
- Figurinhas preservam o tipo MIME, os bytes originais, a animação e os dados necessários para download da mídia, inclusive com `WEBHOOK_FILES=false`.
- Os novos objetos de mídia no MinIO usam chaves por instância e URLs assinadas. A API deixa a política de acesso do bucket sob administração do operador.

As flags `EVENT_IGNORE_GROUP_MUTATIONS=true` e `WEBHOOK_GROUP_PARTICIPANTS=true` permitem preservar os respectivos comportamentos legados. Consulte a [configuração do servidor](../docs/wiki/fundamentos/configuration.md) e a [API de mensagens](../docs/wiki/guias-api/api-messages.md) para detalhes dos contratos e limites.

## Versão 0.7.3-nc.3-rc.3

A candidata preserva o código da RC.2 e inclui melhorias de grupos, recepção e revogação de mensagens.

- Consulta de foto de comunidades pela configuração oficial `IsCommunity` do WhatsMeow quando a consulta comum de grupo retorna foto não autorizada. Mantém o mesmo prazo de consulta e o código de erro original caso a foto continue indisponível.
- Cache de metadados de grupos para webhooks de mensagens, limitado a 64 grupos por conexão, com prazo de 30 segundos, reaproveitamento de consultas simultâneas e invalidação nos eventos de alteração ou entrada em grupo. Não armazena falhas.
- `GET` e `PUT /instance/:instanceId/advanced-settings` informam o bloqueio global e a regra efetiva de recepção de grupos em `ignoreGroupsGlobal` e `ignoreGroupsEffective`, separadamente da configuração salva na instância.
- A revogação de mensagens retorna o horário confirmado pelo WhatsApp, inclusive para exclusões em grupos.

Os contratos de autenticação, o schema e a configuração da Evolution GO permanecem os da RC.2. A sincronização dos nomes da agenda continua usando o endpoint existente `/user/contacts`.

## Versão 0.7.3-nc.2

O Manager inclui discador por instância, áudio bidirecional, toque, controle de microfone, contato e duração. Aplicativos externos podem usar o discador JavaScript ou controlar o próprio fluxo de atendimento com o gateway de chamadas. [Discador externo](../docs/wiki/guias-api/discador-externo.md)

A gravação opcional separa operador e contato em WAV estéreo. O áudio novo expira em 24 horas por padrão e o prazo é configurável. A transcrição concluída continua disponível. É possível configurar Whisper local, Groq ou OpenAI separadamente para gravações de chamadas e áudios de mensagens. [Configuração e API de gravação](../docs/wiki/guias-api/api-call.md#gravar-e-transcrever-chamadas)

As correções da comunidade preservam a animação das figurinhas WebP enviadas por URL, validam a lista de participantes de grupo, corrigem o destino de mensagens enviadas por aparelhos vinculados e permitem a exclusão por administrador de grupo. [PR #166](https://github.com/evolution-foundation/evolution-go/pull/166) · [PR #180](https://github.com/evolution-foundation/evolution-go/pull/180) · [PR #191](https://github.com/evolution-foundation/evolution-go/pull/191) · [PR #252](https://github.com/evolution-foundation/evolution-go/pull/252)

## Publicada 0.7.3-nc.1

O histórico integra a tag oficial `0.7.3`. O fork já usava o Whatsmeow `54038813c47f`, o schema 16 e o pool PostgreSQL compartilhado. A integração traz o registro explícito do driver PostgreSQL, o prazo de 60 segundos para preparar o armazenamento de autenticação e o limite de uma conexão para o armazenamento SQLite. [Release oficial](https://github.com/evolution-foundation/evolution-go/releases/tag/0.7.3)

`POST /user/block`, `POST /user/unblock` e `GET /user/blocklist` retornam `AddressingMode` e `Items`, incluindo as entradas inativas informadas pelo provedor. `DHash` e `JIDs` continuam disponíveis para os consumidores atuais. O manifesto registra a origem e a versão. [Manifesto](RELEASE.json)

Os builds nativos AMD64 e ARM64 passaram nos testes Go, no vet, no detector de corridas e em 43 testes de mídia por arquitetura. Em PostgreSQL descartável local, 64 inicializações reutilizaram o pool e a nc.1 abriu três sessões sintéticas no schema 16. A nc.6 voltou a ler a mesma amostra. A validação com contas reais segue pendente. [Execução nativa](https://github.com/oinandocosta/evolution-go/actions/runs/48092728604)

A tag `nandocosta/evolution-go:0.7.3-nc.1` usa o índice `sha256:f31f32bb127b1cf1565c7e709353c8359a7ec04078679fc496242076ef72de8d`. Esse índice também recebeu a tag `latest` na publicação da nc.1. A consulta anônima ao registro confirmou as duas variantes homologadas. [GitHub](https://github.com/oinandocosta/evolution-go/releases/tag/0.7.3-nc.1) · [Docker Hub](https://hub.docker.com/r/nandocosta/evolution-go/tags?name=0.7.3-nc.1)

## Publicada 0.7.2-nc.6

Versão publicada baseada na nc.5 para corrigir o tratamento de consultas de foto. WhatsMeow, Go, dependências, autenticação, configurações e modelo de conexão permanecem os mesmos da nc.5. Esta release não acrescenta migrações ao schema 16.

## Fotos de contato

O sucesso mantém os metadados em `data.url`; download e armazenamento continuam no consumidor PHP. Anteriormente, ausência de foto e consulta não autorizada pelo WhatsApp eram convertidas em HTTP 500 indistinguível de falha interna. Agora:

| Situação | HTTP | code |
| --- | --- | --- |
| Foto não disponível, resposta nula ou URL vazia | 404 | PROFILE_PICTURE_NOT_SET |
| WhatsApp não autorizou a consulta da foto | 403 | PROFILE_PICTURE_UNAUTHORIZED |
| Falha interna ou inesperada na consulta | 500 | AVATAR_QUERY_FAILED |

Os demais status de validação, sessão, limite e timeout são preservados, assim como o campo público `error`. O consumidor PHP reconhece somente os pares 403/404 e códigos correspondentes como foto indisponível; não mascara 500 genérico, erro de autenticação ou resposta inesperada. Mantém foto existente, downloads `data.url`, formato legado e armazenamento privado.

O diagnóstico registra categoria, estágio, código IQ numérico, duração, preview e servidor do alvo efetivo, sem telefone, JID completo, URL assinada, token, XML ou erro bruto. Uma recusa do WhatsApp não comprova que a foto é privada: tokens ou políticas do provedor também podem impedir acesso. Não há tentativa de contornar restrições de privacidade nem mudança especulativa de JID/preview.

## Verificação

O build exige testes Go, vet e race em 12 pacotes. Os contratos 403/404/500, retorno nulo/URL vazia, preservação de geração e sanitização são testados. O consumidor PHP passou 90 testes e 636 assertions isolados, com HTTP/storage simulados e SQLite em memória, incluindo consulta, download e salvamento. A validação no servidor deve correlacionar uma tentativa nova do job com o código retornado e a categoria registrada pela Evolution GO.

Histórico: [nc.5](RELEASE-nc5.md), [nc.4](RELEASE-nc4.md), [nc.3](RELEASE-nc3.md). A nc.5 já validou a migração 14→16 com 3 sessões sintéticas, 19 tabelas e retorno ao código nc.4. Configurações e credenciais das instâncias não são alteradas por este patch.

A homologação multiarch passou no Dockerfile canônico com testes Go, vet e race em runners nativos AMD64 e ARM64. Na imagem ARM64 final, passaram 43 testes de runtime sem SKIP, incluindo miniatura PDF. QR live, PostgreSQL opt-in e migração sintética entre arquiteturas foram verificados separadamente no histórico local por emulação; não foram repetidos nessa CI. Esses testes não comprovam pareamento, entrega real ou estabilidade prolongada em ARM64.

## Atualização

Publicar cada release em uma nova tag fixa, preservando as versões anteriores. A promoção AMD64 anterior fez `latest` apontar para a imagem fixa nc.6. Após a homologação nativa ARM64, `latest` passou a apontar para um índice com exatamente duas variantes: o manifest AMD64 já publicado, preservado, e a imagem ARM64 aprovada no GitHub Actions. A tag fixa `0.7.2-nc.6` continua AMD64 e não foi sobrescrita.

| Tag | Plataformas e finalidade |
| --- | --- |
| `nandocosta/evolution-go:latest` | Linux AMD64 e ARM64; índice promovido após validação. |
| `nandocosta/evolution-go:0.7.2-nc.6-multiarch` | O mesmo índice aprovado das duas arquiteturas. |
| `nandocosta/evolution-go:0.7.2-nc.6` | Tag fixa AMD64 existente, preservada. |
| `nandocosta/evolution-go:0.7.2-nc.6-arm64` | Variante ARM64 nativa aprovada. |

A [execução nativa](https://github.com/oinandocosta/evolution-go/actions/runs/41948461407) foi build-only. A publicação posterior usou o tar ARM já aprovado, sem recompilar, e preservou o manifest AMD64 anterior. Pulls anônimos e smoke tests das duas variantes passaram. As identidades estão no [registro multiarch](evidence/arm64/artifact.json). Essa publicação não fez redeploy nem alterou configurações ou sessões em produção.

Atualizar `latest` no registro não modifica um contêiner já em execução: é necessário fazer pull e redeploy para aplicar uma nova versão. A stack atual usa `image: nandocosta/evolution-go:latest`, sem digest na referência. Preservar ambiente, volumes, banco, rede e licença ao atualizar, e conferir as sessões e o tráfego após a troca.

A stack em produção usa `CONNECT_ON_STARTUP=true`, conforme opção aprovada. Na inicialização, a aplicação tenta retomar as instâncias marcadas como conectadas no banco, respeitando o filtro `CLIENT_NAME` quando definido. Essa retomada reutiliza as credenciais existentes, sem logout ou novo pareamento; instâncias marcadas como desconectadas não são iniciadas por essa flag.

LICENSE, NOTICE, TRADEMARKS e ativação são preservados. Evidências desta release: `evidence/nc6`.

## Validação em produção

Publicada e aplicada por digest fixo no Portainer. O Compose foi comparado integralmente: somente a imagem mudou. O contêiner PostgreSQL permaneceu o mesmo. As três sessões antes online retomaram e responderam Connected=true e LoggedIn=true, sem logout ou QR.

Consulta da própria foto: HTTP200, data.url e data.id presentes. O contato investigado: HTTP403 em preview, tamanho completo e LID autoritativo; categoria PROFILE_PICTURE_UNAUTHORIZED, IQ401. A sessão foi localizada e não tinha token de privacidade local para esse alvo. Isso restringe o diagnóstico, sem provar privacidade nem garantir renovação do token. A tentativa do job PHP concluiu após o novo contrato. Nenhuma mensagem de teste foi enviada. Envio/recebimento por tráfego passivo permanece dependente de tráfego observado.

O consumidor PHP publicado em c39a2e9 conserva data.id, respeita o intervalo também sem foto, permite recuperar arquivo perdido e aproveita PictureID recebido sem realizar /user/info desnecessário. Jobs antigos permanecem compatíveis. Em produção, repetir o job do contato dentro do intervalo concluiu sem nova consulta /user/avatar. Assinaturas PICTURE existentes e variáveis de ambiente não foram modificadas.

Em atualização operacional posterior, a stack passou a usar `latest` sem digest e `CONNECT_ON_STARTUP=true`. A comparação do Compose confirmou somente essas duas alterações aprovadas. A imagem efetiva continuou sendo a nc.6, o PostgreSQL permaneceu no mesmo contêiner e as sessões anteriormente online retomaram automaticamente; as demais permaneceram offline. O histórico acima registra a aplicação inicial por digest fixo.
