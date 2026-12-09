# Discador para sistemas externos

Use `call-controller.mjs` para incorporar chamadas de voz do WhatsApp à sua própria interface. O gateway mantém uma sessão do Evolution GO por instância mesmo quando o painel do operador está fechado. Qualquer backend pode integrar o recurso implementando o contrato HTTP abaixo. Para uma instância usada por um só operador de cada vez, também é possível [abrir a sessão diretamente com um ticket](./api-call.md#abrir-uma-sessão).

## Receber e encaminhar chamadas

1. O gateway recebe a chamada pelo WebSocket da instância e consulta seu backend com `instanceId`, `callId`, `number` e `peer`.
2. Seu backend resolve o escopo da instância e seleciona o operador conforme a regra da aplicação. Use `peer` como identificador do contato quando o WhatsApp fornecer o JID e deixar `number` vazio.
3. O gateway envia a oferta ao operador indicado. Se ele conectar durante o toque, recebe a oferta em andamento. Seu backend pode usar a decisão de encaminhamento para notificá-lo no canal privado da aplicação.
4. O operador pode atender, recusar ou desligar. Ao ligar, o gateway pede ao backend autorização para aquela combinação de operador, instância e número.

Retorne um operador de cobertura quando a operação exigir. Uma resposta vazia deixa a conta WhatsApp tocar normalmente. Chamadas em instâncias diferentes podem ocorrer em paralelo. Cada instância tem uma sessão de controle e uma chamada por vez.

## Contrato entre o gateway e o aplicativo

Implemente estas rotas internas no backend do aplicativo e valide o cabeçalho `X-Call-Gateway-Key` em todas. Use o mesmo identificador `operatorId` nas três rotas. Se o aplicativo atende várias organizações, diferencie os operadores de cada organização.

| POST interno | Corpo JSON | Resposta `200` |
| --- | --- | --- |
| `/internal/voip/authorize` | `{"instanceId":"ID"}` e cookie da sessão do portal | `{"operatorId":"OPERADOR"}` após validar a sessão e o acesso à instância |
| `/internal/voip/assign` | `{"instanceId":"ID","callId":"CHAMADA","number":"+12025550102","peer":"JID"}` | `{"operatorId":"OPERADOR","contact":{"name":"Nome","referenceId":"123"}}` ou `{}` quando não houver destino |
| `/internal/voip/authorize-dial` | `{"instanceId":"ID","operatorId":"OPERADOR","number":"+12025550102"}` | `{"name":"Nome","referenceId":"123"}` ou `{}` para autorizar um destino sem contato associado |

Devolva `403` quando a sessão, a instância ou a discagem estiver fora das permissões do operador. Resolva o escopo pelo cadastro da instância no servidor. O gateway usa o `operatorId` autorizado no upgrade para as chamadas de saída e a resposta de `assign` para as chamadas de entrada. `referenceId` é opcional e pode identificar um contato, uma conversa, um chamado ou outro registro do aplicativo. Se registrar o histórico, use `instanceId` e `callId` para reconhecer eventos da mesma ligação.

Somente `authorize` recebe o cookie do navegador e deve validar a sessão do aplicativo. As outras rotas recebem a identidade já resolvida ou os dados da oferta. Para incorporar o gateway diretamente a um servidor Go, forneça as mesmas operações nos callbacks `Authorize`, `Assign` e `AuthorizeDial` de [`gateway.Config`](../../../pkg/call/gateway/gateway.go).

## Iniciar o gateway

Salve as chaves fora do diretório público. O gateway lê um arquivo JSON com as conexões autorizadas. Use a chave da instância cadastrada no EvoGo.

```json
{
  "ID_DA_INSTANCIA": {
    "url": "https://evogo.example.com",
    "apiKey": "CHAVE_DA_INSTANCIA"
  }
}
```

Defina `EVOGO_CALL_INSTANCES_FILE` com o caminho do arquivo, `EVOGO_CALL_APP_URL` com a URL base do backend integrado e `EVOGO_CALL_GATEWAY_KEY` com o segredo compartilhado das rotas internas. O gateway escuta em `127.0.0.1:8091` por padrão. Use `EVOGO_CALL_GATEWAY_ADDR` para definir o endereço na rede interna do ambiente.

```sh
go build -o call-gateway ./cmd/call-gateway
./call-gateway
```

Habilite chamadas na instância, mantenha a recusa automática desligada e desconecte qualquer outro discador da instância antes de iniciar o gateway. O gateway solicita um ticket novo ao reconectar. Para controlar a chamada e o áudio, exponha o WebSocket **na origem HTTPS do aplicativo** e preserve o host, a origem e o cookie de sessão. O exemplo usa Nginx.

```nginx
location /voip/socket {
    proxy_pass http://127.0.0.1:8091;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_read_timeout 60s;
}
```

## Conectar sua interface

Sirva `call-controller.mjs`, `client.mjs`, `browser-audio.mjs` e `capture.js` de `/call/pilot/ui/` juntos na origem do aplicativo. Abra a sessão quando o operador ficar disponível e mantenha-a aberta enquanto ele puder atender. O navegador solicita o microfone quando o operador clica em **Atender** ou **Ligar**.

```js
import { connectCallController } from "/voip/ui/call-controller.mjs";

const session = await connectCallController({
    url: `/voip/socket?${new URLSearchParams({ instanceId })}`,
    instanceId,
    onState: renderizarDiscador,
    onError: mostrarErro,
    onClose: mostrarDesconexao,
});

botaoLigar.onclick = () => session.dial(numeroDoContato).catch(mostrarErro);
botaoAtender.onclick = () => session.answer().catch(mostrarErro);
botaoRecusar.onclick = () => session.reject();
botaoDesligar.onclick = () => session.hangup();
botaoMutar.onclick = () => session.mute(!session.muted);
seletorMicrofone.onchange = () => session.selectInput(seletorMicrofone.value).catch(mostrarErro);
```

Exiba `phase`, `direction`, `contact.name` ou `contactName`, `number` e `durationSeconds` conforme chegarem. Use `contact.referenceId` para abrir o registro associado quando seu backend fornecer esse valor. `ready` indica a conexão do gateway com o EvoGo e `available` indica se a instância pode iniciar uma ligação. Operadores autorizados recebem a disponibilidade da instância. O operador que controla a chamada recebe a oferta e o áudio. Use `await session.inputs()` para listar os microfones e `session.close()` ao sair.

Quando `recordingAvailable` estiver presente, ofereça a opção de gravar a chamada. Passe `{ record: true }` a `session.dial(numero, options)` ou `session.answer(options)` se o operador marcar a opção. Quando `recordingStatus` mudar para `ready` ou `partial`, use `callId` para buscar o WAV, iniciar a transcrição ou consultar seu resultado pelo backend do seu aplicativo. [Rotas de gravação e transcrição](./api-call.md#gravar-e-transcrever-chamadas)

O exemplo HTML usa os mesmos métodos com botões nativos e mostra a transição visual. [Exemplo de discador do portal](../../../nandocosta/examples/portal-voip.html) · [Protocolo e estados do EvoGo](./api-call.md)
