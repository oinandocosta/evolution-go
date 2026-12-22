# API de chamadas do Evolution GO

O piloto MeowCaller oferece chamadas individuais de voz do WhatsApp. O servidor de integração emite um ticket HTTP e a sessão WebSocket troca comandos, estados e áudio nos dois sentidos. A configuração e os testes com telefones estão no [guia do piloto](../../../nandocosta/MEOWCALLER-PILOT.md).

## Abrir uma sessão

1. Abra **Chamadas** no canto inferior direito do Manager. Selecione a conta em **Instância do WhatsApp** e clique em **Conectar discador**. Use **Ativar chamadas** se o Manager pedir. O cabeçalho mostra a conta conectada. Para trocar de instância, desconecte o discador. Para receber chamadas, deixe `rejectCall` desligado nas configurações avançadas e mantenha o discador conectado. Feche a sessão de controle do Manager antes de usar a mesma instância no seu sistema.
2. Envie `POST /call/pilot/ticket` com a chave **da instância** no cabeçalho `apikey`. O corpo está vazio. Uma resposta `200` retorna `{"ticket":"TICKET"}`. O ticket é válido por 30 segundos, de uso único e vinculado à conexão atual da instância. Solicite outro ticket após reconectar.
3. Abra `wss://SEU-EVOGO/call/pilot/socket` e envie `{"ticket":"TICKET"}` como primeira mensagem de texto. Ao receber a primeira mensagem `state`, a sessão está pronta.

~~~bash
curl -X POST "$EVOGO_URL/call/pilot/ticket" \
  -H "apikey: $EVOGO_INSTANCE_KEY"
~~~

| Resposta do ticket | Significado |
| --- | --- |
| `401` | Chave ausente ou inválida |
| `404` | Chamadas ainda não foram habilitadas na instância |
| `409` | A instância já tem um painel ou cliente no controle |
| `503` | Instância de teste desconectada |

O WebSocket autentica o ticket depois do upgrade. A sessão fecha com código `1008` se o ticket estiver vencido, consumido ou indisponível. Em um navegador, mantenha a origem do WebSocket igual à da página ou use um proxy na origem do seu sistema. O proxy precisa encaminhar o upgrade e manter a verificação de origem. Guarde a chave da instância no seu backend e entregue somente o ticket ao navegador.

O Manager usa a chave global nos endpoints `GET /call/pilot/instances/{instanceId}` para consultar o estado da instância, `POST /call/pilot/instances/{instanceId}/enable` para ativar o recurso e `POST /call/pilot/instances/{instanceId}/ticket` para emitir o ticket da instância selecionada. A primeira ativação reconecta o WhatsApp com o pareamento atual. Aguarde `ready: true` para emitir o ticket.

## Comandos

| `action` | Dados | Efeito |
| --- | --- | --- |
| `dial` | `number` com DDI, DDD e número | Origina uma chamada de voz. O piloto consulta o número digitado e usa a normalização brasileira do EvoGo como alternativa quando necessário. |
| `answer` | `callId` recebido em `ringing` | Aceita uma chamada de entrada. |
| `reject` | `callId` recebido em `ringing` | Recusa uma chamada de entrada. |
| `hangup` | `callId` da chamada atual | Encerra a chamada em andamento. |

Exemplo de comando `{"action":"hangup","callId":"CALL_ID"}`. Falhas de comando chegam como `{"type":"error","message":"..."}`.

## Estados, contato e áudio

~~~json
{
  "type": "state",
  "instanceId": "ID_DA_INSTANCIA",
  "phase": "active",
  "direction": "outgoing",
  "callId": "CALL_ID",
  "peer": "123456789012345@lid",
  "number": "+5511999999999",
  "contactName": "Contato de exemplo",
  "startedAt": "2026-01-01T12:00:00Z",
  "connectedAt": "2026-01-01T12:00:06Z",
  "durationSeconds": 4,
  "sampleRate": 16000,
  "frameSamples": 960,
  "sentFrames": 21,
  "receivedFrames": 18
}
~~~

| `phase` | Significado |
| --- | --- |
| `idle` | Sessão de controle pronta |
| `calling` | Ligando |
| `ringing` | Chamada de entrada aguardando atendimento ou confirmação do WhatsApp de que o dispositivo remoto recebeu a chamada de saída |
| `connecting` | Atendimento confirmado, áudio em negociação |
| `active` | Sessão de áudio ativa |
| `ended` | Chamada encerrada |

Se o áudio não conectar em 20 segundos após o atendimento, o piloto encerra a chamada e informa a falha em uma mensagem `error`. A sessão permanece disponível para a próxima chamada.

`direction` é `incoming` ou `outgoing`. `callId`, `direction` e `peer` aparecem quando existe uma chamada identificada. `number` traz o telefone discado ou o telefone de origem quando a oferta do WhatsApp ou a sessão associar um número ao contato. Em ambos os sentidos, `contactName` traz o nome salvo na agenda, o nome comercial ou o nome de perfil disponível na sessão. Os dois campos de identificação são opcionais. Os horários são enviados em RFC 3339. `startedAt` indica o início, `connectedAt` indica quando o áudio conectou e `endedAt` indica o fim. `durationSeconds` conta o tempo com áudio ativo e mantém o valor final em `ended`.

Use `peer` como um JID, inclusive quando terminar em `@lid`. Consulte `POST /user/info` com `{"number":["JID_DO_PEER"]}` e a chave da mesma instância para obter os dados disponíveis. Para a agenda e a foto, consulte o [guia de usuários](./api-user.md). A disponibilidade de cada informação depende do WhatsApp e da relação entre as contas.

Use uma mensagem binária por quadro durante `active`. Cada quadro carrega 960 amostras de PCM mono signed 16-bit little-endian a 16 kHz, ou 1.920 bytes a cada 60 ms. Os contadores mostram os quadros transportados. A escuta em ambos os lados confirma a entrega da voz. Fechar a sessão de controle encerra a chamada assumida por ela.

## Gravar e transcrever chamadas

Defina `VOIP_RECORDINGS_DIR` com o caminho absoluto de um volume privado e persistente. Use `VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE=pt` para fixar o português nas chamadas ou `auto` para o provedor detectar o idioma. Se a variável estiver vazia ou ausente, as gravações herdam `VOIP_TRANSCRIPTION_LANGUAGE`, cujo padrão é `auto`.

Os WAVs novos expiram **24 horas** após a gravação ser salva. Configure `VOIP_RECORDINGS_RETENTION` com uma duração como `48h` ou `168h`. O valor `0` conserva os WAVs novos sem prazo. Cada gravação recebe o prazo vigente ao ser salva. As gravações anteriores sem prazo continuam disponíveis. O EvoGo bloqueia o áudio no horário de expiração e limpa o arquivo no próximo ciclo, a cada 5 minutos. Se uma transcrição estiver em andamento, a limpeza espera a conclusão. A transcrição pronta continua disponível pelo mesmo `callId`.

### Transcrição local

Rode o servidor `whisper.cpp` com um modelo multilíngue em uma rede privada e configure a URL completa de inferência. Quando a URL, o modelo e a chave de chamadas são omitidos, as gravações usam o mesmo servidor local dos áudios de mensagens. Para configurar a URL local apenas para chamadas, defina `VOIP_RECORDINGS_TRANSCRIPTION_URL` com a URL privada. Para desligar a transcrição de chamadas e manter o WAV, defina essa variável com valor vazio e deixe o modelo e a chave de chamadas vazios. [Configuração do whisper.cpp](https://github.com/ggml-org/whisper.cpp/tree/master/examples/server)

~~~dotenv
VOIP_RECORDINGS_DIR=/app/private-recordings
VOIP_RECORDINGS_RETENTION=24h
VOIP_TRANSCRIPTION_URL=http://whisper:8080/inference
VOIP_TRANSCRIPTION_LANGUAGE=pt
VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE=pt
~~~

Você pode rodar a imagem oficial com os modelos montados como arquivos ou empacotar o servidor e os modelos em uma imagem própria. No exemplo abaixo, coloque `ggml-base.bin` e `ggml-silero-v6.2.0.bin` no diretório `models` do servidor e adicione a rede `voip_private` ao serviço Evolution GO, junto com suas redes atuais. No Portainer, use o caminho absoluto do diretório no bind mount. [Modelo Whisper Base](https://huggingface.co/ggerganov/whisper.cpp) · [Modelo de detecção de fala](https://huggingface.co/ggml-org/whisper-vad)

~~~yaml
services:
  whisper:
    image: ghcr.io/ggml-org/whisper.cpp@sha256:8adbaba6fb8993e99f858d256bb957f3a88bab6ddc3618935d60e9757ec886d1
    entrypoint: ["/app/build/bin/whisper-server"]
    command:
      - --host
      - 0.0.0.0
      - --port
      - "8080"
      - --model
      - /models/ggml-base.bin
      - --threads
      - "2"
      - --no-gpu
      - --vad
      - --vad-model
      - /models/ggml-silero-v6.2.0.bin
      - --no-fallback
      - --suppress-nst
    volumes:
      - ./models:/models:ro
    networks: [voip_private]
    cpus: 2.0
    mem_limit: 768m

networks:
  voip_private:
    internal: true
~~~

### Transcrição por API externa

O EvoGo aceita serviços com a API de transcrição compatível com a OpenAI e resposta `verbose_json` com tempos por trecho. Configure URL HTTPS, modelo e chave nas variáveis de cada fluxo. As gravações de chamadas usam `VOIP_RECORDINGS_TRANSCRIPTION_*`. Um provedor externo configurado para mensagens atende apenas a rota de mensagens. Para usar o mesmo provedor nos dois fluxos, configure os dois conjuntos. [Transcrição de áudios de mensagens](./api-messages.md#transcrever-um-áudio-de-mensagem)

Exemplo com Groq.

~~~dotenv
VOIP_RECORDINGS_TRANSCRIPTION_URL=https://api.groq.com/openai/v1/audio/transcriptions
VOIP_RECORDINGS_TRANSCRIPTION_MODEL=whisper-large-v3
VOIP_RECORDINGS_TRANSCRIPTION_API_KEY=
VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE=pt
~~~

Na Groq, também é possível usar `whisper-large-v3-turbo`. Na OpenAI, use `https://api.openai.com/v1/audio/transcriptions` na URL e `whisper-1` como modelo. [Groq](https://console.groq.com/docs/speech-to-text) · [OpenAI](https://developers.openai.com/api/docs/guides/speech-to-text)

Quando alguém solicita a transcrição de uma chamada, o EvoGo envia o áudio por HTTPS ao provedor de chamadas. Cada canal segue separadamente e o texto identifica o operador, o contato e os tempos. As transcrições já concluídas são reutilizadas.

### Usar a gravação e a transcrição

Quando o estado informar `recordingAvailable: true`, marque **Gravar esta chamada** no discador ou envie `record: true` em `dial` ou `answer`. Avise o contato antes de gravar. Cada chamada exige uma escolha. Use `recordingStatus` para acompanhar `recording`, `saving`, `ready` ou `partial`. `empty` indica que nenhum áudio foi capturado. `failed` indica uma falha na gravação. Uma gravação guarda até uma hora de áudio.

No Manager, ative o switch antes de tocar em **Ligar** ou **Atender**. Ao encerrar, abra **Última gravação** no discador para ouvir, baixar o WAV ou gerar a transcrição. O texto identifica o operador e o contato com os tempos de cada trecho. Ao usar `whisper.cpp`, ative a detecção de voz com `--vad` e `--vad-model` para reduzir transcrições durante pausas.

~~~json
{"action":"dial","number":"+5511999999999","record":true}
{"action":"answer","callId":"CALL_ID","record":true}
~~~

Use a chave da instância no cabeçalho `apikey`. Considere `/call/pilot/recordings/{callId}` como a base das rotas abaixo. No Manager, use a chave global e a base `/call/pilot/instances/{instanceId}/recordings/{callId}`.

| Método e caminho | Resposta |
| --- | --- |
| `GET` na base | `200` com o estado da gravação, `channels`, `sampleRate`, disponibilidade do transcritor e `audioExpiresAt` quando houver um prazo. Depois do prazo, o estado é `expired` |
| `GET /audio` | `200` com WAV estéreo de 16 kHz. Operador à esquerda e contato à direita. Após o prazo, retorna `410` |
| `POST /transcript` | `202` em processamento ou `200` se o resultado já estiver pronto |
| `GET /transcript` | `200` com `idle`, `processing`, `ready` ou `failed` |

O `404` cobre gravações ausentes, pendentes ou de outra instância. As rotas de transcrição retornam `410` quando o WAV já expirou e ainda falta uma transcrição. O `503` ao iniciar a transcrição indica falta de configuração. O `429` indica outro trabalho em processamento. Aguarde e repita o pedido. Para acompanhar, consulte o GET em intervalos de alguns segundos. Para repetir uma falha, envie um novo POST.

Durante a transcrição, um limite de uso retornado pelo provedor mantém o estado em `processing` com `retryAt` no formato RFC 3339. O EvoGo aguarda esse horário e tenta novamente o trecho pendente, preservando os trechos já processados. No Groq, cada envio contém até cinco minutos de áudio de um único canal. Se a espera ultrapassar o prazo de 30 minutos do trabalho, o estado passa para `failed` com `failure: "rate_limit"`.

~~~json
{
  "callId": "CALL_ID",
  "status": "ready",
  "segments": [
    {"speaker":"operator","startSeconds":0.5,"endSeconds":1.5,"text":"Olá!"},
    {"speaker":"contact","startSeconds":1.6,"endSeconds":2.5,"text":"Bom dia."}
  ]
}
~~~

O EvoGo guarda o áudio e o texto no volume configurado. Defina a retenção de acordo com seu atendimento. Em uma integração externa, vincule o `callId` ao atendimento no seu backend e autorize cada consulta. Encaminhe a solicitação com a chave da instância mantida no servidor.

## Emitir o ticket no backend

O exemplo abaixo usa uma rota web do Laravel com sessão e proteção CSRF. Defina a habilidade `use-voip-instance` de acordo com as permissões do seu portal. Configure `services.evogo.instances` como um mapa por UUID da instância, com `url` e `api_key` definidos no servidor. A resposta entrega um ticket de uso único e o endereço do proxy na origem do portal.

~~~php
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Gate;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Route;

Route::post('/api/whatsapp-calls/session', function (Request $request) {
    $instanceId = $request->validate(['instanceId' => ['required', 'uuid']])['instanceId'];
    Gate::authorize('use-voip-instance', $instanceId);

    $instance = config('services.evogo.instances', [])[$instanceId] ?? null;
    abort_unless($instance, 404, 'Instância indisponível.');

    try {
        $reply = Http::acceptJson()
            ->withHeaders(['apikey' => $instance['api_key']])
            ->withoutRedirecting()
            ->connectTimeout(3)
            ->timeout(5)
            ->send('POST', rtrim($instance['url'], '/').'/call/pilot/ticket');
    } catch (ConnectionException $error) {
        abort(503, 'Instância indisponível.');
    }

    if ($reply->status() === 409) {
        abort(409, 'A instância já está em uso por outro discador.');
    }
    $ticket = $reply->json('ticket');
    abort_unless($reply->ok() && is_string($ticket) && $ticket !== '', 503, 'Não foi possível emitir o ticket.');

    return response()->json([
        'ticket' => $ticket,
        'url' => '/whatsapp/call/socket',
    ])->header('Cache-Control', 'no-store');
})->middleware('auth');
~~~

Encaminhe `/whatsapp/call/socket` ao EvoGo no proxy da mesma origem. Preserve o `Host` e o `Origin` da página para a verificação do WebSocket. Este exemplo usa o serviço EvoGo pelo endereço interno da rede.

~~~nginx
location /whatsapp/call/socket {
    proxy_pass http://evolutiongo:4000/call/pilot/socket;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_read_timeout 60s;
}
~~~

## Discador flutuante para seu sistema

Sirva `dialer.mjs`, `dialer.css`, `client.mjs`, `browser-audio.mjs` e `capture.js` de `/call/pilot/ui/` no mesmo diretório da sua aplicação. Inclua o CSS na página. Use HTTPS e permita o microfone ao ligar ou atender. O botão **Microfone** abre a seleção de dispositivos. Os nomes dependem da permissão do navegador. O tom de chamada toca localmente em `calling` e `ringing` de saída e para no atendimento. Ao receber `ended`, o discador toca um sinal curto no navegador de quem ligou ou atendeu pelo painel. Recolher o painel mantém a chamada em andamento.

O exemplo Blade recebe `$instanceId`, `$instanceName` e `$numeroDoContato` da tela de atendimento. Use `onState` para refletir os estados e a duração na interface ou registrar o resultado no seu histórico.

~~~html
<link rel="stylesheet" href="/whatsapp/dialer/dialer.css">
<meta name="csrf-token" content="{{ csrf_token() }}">
<button type="button" id="call-contact"
    data-instance-id="{{ $instanceId }}"
    data-instance-name="{{ $instanceName }}"
    data-number="{{ $numeroDoContato }}">Ligar para o contato</button>
<output id="call-status" aria-live="polite"></output>
<script type="module">
    import { mountCallDialer } from "/whatsapp/dialer/dialer.mjs";

    const button = document.getElementById("call-contact");
    const status = document.getElementById("call-status");
    const { instanceId, instanceName, number } = button.dataset;
    const csrf = document.querySelector('meta[name="csrf-token"]').content;
    const dialer = mountCallDialer(document.body, {
        instanceId,
        instanceName,
        async getTicket(signal, selectedId) {
            const response = await fetch("/api/whatsapp-calls/session", {
                method: "POST",
                headers: { "Content-Type": "application/json", "Accept": "application/json", "X-CSRF-TOKEN": csrf },
                body: JSON.stringify({ instanceId: selectedId }),
                signal,
            });
            const result = await response.json();
            if (!response.ok) throw new Error(result.message || "Não foi possível abrir o discador.");
            return result;
        },
        onState(state) {
            if (state.phase === "ended" && state.connectedAt) {
                status.textContent = `Chamada encerrada após ${state.durationSeconds} segundos.`;
            } else {
                status.textContent = "";
            }
        },
    });
    button.onclick = () => dialer.open(number);
    window.addEventListener("pagehide", () => dialer.destroy(), { once: true });
</script>
~~~

Ao trocar a instância em seu sistema, finalize a ligação, chame `dialer.destroy()` e monte o discador com o novo ID. A abertura via `open(number)` preenche o número para o operador confirmar a discagem.

Para oferecer seleção no próprio discador, passe `loadInstances(signal)` devolvendo os pares `{ id, name }` disponíveis para o operador. Nesse modo, o operador escolhe uma instância e conecta o discador. `getTicket(signal, instanceId)` recebe o ID selecionado junto com o sinal de cancelamento. O cabeçalho mostra a instância durante a sessão. Para trocar de conta, o operador desconecta o discador e escolhe outra instância.

| Opção ou método | Comportamento |
| --- | --- |
| `instanceId`, `instanceName` | Instância inicial e nome mostrado no discador |
| `loadInstances(signal)` | Lista autorizada quando o operador pode escolher uma instância |
| `getTicket(signal, instanceId)` | Emite ticket no backend e devolve `{ ticket, url }` para cada conexão |
| `inspectInstance(signal, instanceId)` | Consulta opcional do pareamento e disponibilidade da instância |
| `enableInstance(signal, instanceId)` | Ativação opcional, quando o operador tiver essa permissão |
| `onState(state)`, `onMinimize()` | Eventos de estado da chamada e recolhimento do discador |
| `open(number)` | Abre o painel e, se estiver livre, preenche o número opcional |
| `suggestInstance(id, name)` | Sugere uma instância enquanto o discador estiver sem seleção |
| `isBusy`, `isOpen`, `isExpanded` | Indicam chamada ou ação em curso, sessão ou painel aberto e painel expandido |
| `destroy()` | Encerra a sessão, libera o microfone e remove o discador |

Com o discador conectado por uma ação do operador, uma entrada em `ringing` com `direction: "incoming"` abre o painel e toca um alerta no navegador. O toque para ao **Atender**, **Recusar**, no encerramento remoto ou na desconexão do discador. O navegador libera o toque na interação que conecta o discador. A conversa pede acesso ao microfone ao atender ou ligar. Se o navegador perder a sessão, obtenha um ticket novo. Consulte `error` para mostrar falhas de comando e `ended` para encerrar a sessão visual e congelar a duração. Cada instância controla uma chamada individual de voz por vez.

## Cliente JavaScript para interface própria

Sirva `call-controller.mjs`, `client.mjs`, `browser-audio.mjs` e `capture.js` da pasta `/call/pilot/ui/` na mesma origem do seu sistema. O controlador fornece `dial`, `answer`, `reject`, `hangup`, `mute`, `inputs`, `selectInput` e `close`. Passe `onState`, `onError` e `onClose` para conectar os eventos à sua interface. O gateway permite que o seu backend encaminhe a oferta quando vários operadores usam a mesma instância. [Gateway, autorização e exemplo completo](./discador-externo.md)

Se a interface precisar tratar o PCM diretamente, use `openCallSocket` de `client.mjs`. O exemplo supõe que seu backend já emitiu um ticket e devolveu a URL do socket.

~~~js
import { openCallSocket } from "./client.mjs";
import { BrowserCallAudio } from "./browser-audio.mjs";

const audio = new BrowserCallAudio();
let state;
const session = await openCallSocket({
    url: socketURL,
    ticket,
    onState: (next) => {
        state = next;
        renderizarEstado(next);
        if (next.phase === "ended") audio.stop();
    },
    onAudio: (pcm) => audio.play(pcm),
    onError: mostrarErro,
    onClose: () => audio.stop(),
});

// Execute no clique do botão Ligar e peça permissão de microfone.
async function ligar(number) {
    if (await audio.start(state, (pcm) => {
        if (state.phase === "active") session.sendAudio(pcm);
    })) session.command("dial", { number });
}

// Use o mesmo início de áudio no clique do botão Atender.
function encerrar() {
    if (state.callId) session.command("hangup", { callId: state.callId });
}
~~~

No **API Tester** do Manager, procure **Call → Emitir ticket do piloto de chamadas** e preencha o `apikey` com a chave da instância. As operações de configuração por instância ficam no grupo **Call** e usam a chave global. Para exercitar o socket, use o discador da instância ou seu cliente de WebSocket. A operação `GET /call/pilot/socket` documenta o upgrade no Swagger.

## Chamadas simultâneas

Ative cada instância que participará do teste e abra um socket para cada uma. Cada instância aceita uma sessão de controle e uma chamada por vez. Separe o estado da interface pelo par `instanceId` e `callId`. Para validar duas ligações reais, mantenha ambas ativas, confira a voz nos dois sentidos e encerre uma enquanto a outra permanece ativa.

## Rejeitar uma chamada por HTTP

O endpoint existente `POST /call/reject` usa a chave da instância e recebe `callCreator` e `callId`. Em um webhook configurado para eventos de chamada, obtenha esses valores de `data.CallCreator` e `data.CallID` no evento `CallOffer`.

~~~json
{
  "callCreator": "5511999999999@s.whatsapp.net",
  "callId": "CALL_ID"
}
~~~

A resposta `200` é `{"message":"success"}`. Para os eventos entregues por webhook e outros canais, consulte o [sistema de eventos](../recursos-avancados/events-system.md).
