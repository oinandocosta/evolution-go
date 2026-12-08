# Piloto local de chamadas com MeowCaller

O piloto usa a conta do WhatsApp já pareada na instância de teste. A tela abre um canal de áudio para uma ligação de voz individual, com discagem, atendimento, recusa e encerramento. Use um ambiente descartável com banco e volumes próprios e duas contas autorizadas para o teste.

## Iniciar

1. No checkout do piloto, gere a imagem local com `docker build --build-arg VERSION=0.7.3-nc.1-meowcaller-pilot -t evolution-go-local:0.7.3-nc.1-meowcaller-pilot .`.
2. Inicie a imagem na stack de teste com a configuração e a ativação normais do Evolution GO. Pareie uma conta de teste pelo Manager.
3. Clique em **Chamadas** no canto inferior direito do Manager, selecione a conta em **Instância do WhatsApp** e clique em **Conectar discador**. Na primeira vez, confirme em **Ativar chamadas**. O serviço prepara a sessão de voz ao reconectar a própria instância e mantém o pareamento. Instâncias habilitadas em `MEOWCALLER_PILOT_INSTANCE_ID` já aparecem ativadas. Para escolher outra conta, use **Desconectar discador** quando estiver disponível.
4. Use o discador em HTTPS ou localhost. Use fones para distinguir o áudio remoto e evitar retorno acústico. O painel antigo em `/call/pilot` também aceita a chave da instância para diagnóstico.

Para receber ligações, deixe a recusa automática desligada nas configurações avançadas da instância de teste. Pela API, use `PUT /instance/{instanceId}/advanced-settings` com a chave da instância e o JSON `{"rejectCall":false}`.

## Validar

1. Com o painel conectado, digite o telefone da segunda conta com o código do país. Clique em **Ligar** e permita o microfone. Confira o estado e o tom de chamada no painel antes de atender no telefone.
2. Fale primeiro pelo navegador e depois pelo telefone. Confira a voz dos dois lados e a duração. Clique em **Mutar**, confirme que o navegador continua ouvindo e reative o microfone. Com outro microfone disponível, altere a seleção durante a ligação e repita a fala. Clique em **Desligar**.
3. Ligue da segunda conta para a conta pareada. Confirme que apareceu **Chamada recebida**, clique em **Atender** e repita a fala nos dois sentidos.
4. Repita uma chamada de entrada usando **Recusar** e confira a transição no telefone.

Na imagem `0.7.3-nc.1-meowcaller-pilot.3`, chamadas de entrada e de saída em uma instância tiveram voz confirmada nos dois sentidos. Na imagem com sessões independentes, os testes automatizados exercitam duas instâncias com chamadas ativas e áudio sintético isolado. Para homologar simultaneidade com o relay do WhatsApp, mantenha uma ligação ativa em cada instância. Confira a voz em ambos os sentidos, encerre uma ligação e confira que a outra continua.

## Interface do piloto

O `POST /call/pilot/ticket` usa a chave **da instância** no cabeçalho `apikey`. O cliente abre `/call/pilot/socket` via WebSocket e envia `{"ticket":"..."}` como primeira mensagem. O ticket vale por 30 segundos, é consumido uma vez e fica preso à geração da instância. Cada instância tem uma sessão de controle e uma chamada por vez.

O servidor envia as fases, horários, duração, número quando conhecido e os contadores em JSON. O cliente envia `dial` com `number`, ou `answer`, `reject` e `hangup` com o `callId` anunciado na fase atual. O campo JSON se chama `action`. Mensagens binárias completas transportam áudio PCM mono, signed 16-bit little-endian, a 16 kHz, com 960 amostras por quadro. Recolher o discador mantém a chamada. Desconectar a sessão ou reiniciar a instância encerra uma chamada já assumida pelo painel.

MeowCaller usa a revisão `340c88942287` do PR #26, fixada no fork do autor. Ela preserva a base `27a3c6b18657` e abre os relays de mídia oferecidos para cada chamada individual. Faça os testes de voz após atualizar o Whatsmeow ou a revisão do MeowCaller. [Código da correção](https://github.com/purpshell/meowcaller/commit/340c8894228735e3c9daad7126835b0f32a2c628)

Em chamadas de saída, o adaptador anuncia o relay preferencial da oferta e informa o transporte ao aparelho que atendeu. O MeowCaller recebe áudio pelas rotas oferecidas que conseguiu abrir, inclusive quando o celular escolhe outra. Os logs registram quantos relays foram abertos, a confirmação do WhatsApp e os primeiros pacotes de áudio. [MeowCaller PR #26](https://github.com/purpshell/meowcaller/pull/26)

O **Dashboard** do Manager reúne as métricas. O item **Documentação** no menu abre `/manager/documentacao` com os guias VoIP e os links para o piloto, o Swagger e o API Tester. [Protocolo, contato e exemplo JavaScript](../docs/wiki/guias-api/api-call.md) · [Dashboard e relatórios](../docs/wiki/guias-api/api-dashboard.md)

Para ligar e atender a partir de uma interface própria, use o controlador JavaScript e o gateway. Cada aplicativo decide qual operador recebe a oferta. [Configuração e exemplo para sistemas externos](../docs/wiki/guias-api/discador-externo.md)

## Atualizar o Manager

O fork distribui o Manager compilado em `manager/dist`. Ao incorporar um bundle novo do upstream, preserve o item de navegação e a rota `/manager/documentacao`. O Dashboard e o guia são montados em `data-evogo-page`, e o crédito compartilhado é montado em `data-evogo-credit-host` no menu e no login. Os templates e as URLs dos assets estão em `manager/dist/index.html`. Confira no navegador o espaçamento até o fim do relatório, a navegação e o discador durante a troca de tela.

Execute também uma consulta no API Tester. O bundle atual converte `AxiosHeaders` com `toJSON()` antes de listar os cabeçalhos da resposta. Se o upstream ainda chamar `forEach()` nesses cabeçalhos, reaplique a conversão e atualize a URL do bundle no HTML para renovar o cache.

## Correções do upstream

- O produtor NATS fica desabilitado quando `NATS_URL` está vazio. [PR #244](https://github.com/evolution-foundation/evolution-go/pull/244)
- A reconexão automática verifica se o dispositivo está pareado e se o evento veio do cliente atual. O fluxo de QR controla o prazo de pareamento e a nova tentativa solicitada pelo operador. [PR #192](https://github.com/evolution-foundation/evolution-go/pull/192) · [PR #240](https://github.com/evolution-foundation/evolution-go/pull/240)
- O campo opcional `participant` permite que administradores de grupo excluam mensagens de outros membros pela API. O WhatsApp aplica as permissões e o prazo de exclusão. [PR #252](https://github.com/evolution-foundation/evolution-go/pull/252) · [API de mensagens](../docs/wiki/guias-api/api-messages.md#deletar-mensagem)

O runtime do fork já serializa a inicialização por instância e rejeita gerações substituídas. O discador consulta o número no formato informado e tenta a variante normalizada quando o WhatsApp não encontra o contato. [PR #239](https://github.com/evolution-foundation/evolution-go/pull/239) · [PR #208](https://github.com/evolution-foundation/evolution-go/pull/208)

As mudanças nos botões e nas listas dependem de validação de entrega no WhatsApp. O PR de botões de resposta e listas também requer alterações no Whatsmeow. A fila durável de webhooks envolve persistência de payloads e configuração de retenção. Essas propostas seguem em avaliação separada. [PR #251](https://github.com/evolution-foundation/evolution-go/pull/251) · [PR #246](https://github.com/evolution-foundation/evolution-go/pull/246) · [PR #250](https://github.com/evolution-foundation/evolution-go/pull/250)
