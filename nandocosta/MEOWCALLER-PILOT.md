# Piloto local de chamadas com MeowCaller

O piloto usa a conta do WhatsApp já pareada na instância de teste. A tela abre um canal de áudio para uma ligação de voz individual, com discagem, atendimento, recusa e encerramento. Use um ambiente descartável com banco e volumes próprios e duas contas autorizadas para o teste.

## Iniciar

1. No checkout do piloto, gere a imagem local com `docker build --build-arg VERSION=0.7.3-nc.1-meowcaller-pilot -t evolution-go-local:0.7.3-nc.1-meowcaller-pilot .`.
2. Inicie a imagem na stack de teste com a configuração e a ativação normais do Evolution GO. Pareie uma conta de teste e obtenha o ID da instância pelo Manager ou por `GET /instance/all`.
3. Configure `MEOWCALLER_PILOT_INSTANCE_ID` com esse ID e reinicie a stack de teste. Conecte a instância, caso a sua stack não use a retomada automática.
4. Abra `/call/pilot` por HTTPS ou em localhost. Conecte com a chave **da instância**. Use fones para distinguir o áudio remoto e evitar retorno acústico.

Com a variável vazia, as rotas e o adaptador de chamadas ficam desativados.

Para receber ligações, deixe a recusa automática desligada nas configurações avançadas da instância de teste. Pela API, use `PUT /instance/{instanceId}/advanced-settings` com a chave da instância e o JSON `{"rejectCall":false}`.

## Validar

1. Com o painel conectado, digite o telefone da segunda conta com o código do país. Clique em **Ligar** e permita o microfone. Atenda no telefone.
2. Fale primeiro pelo navegador e depois pelo telefone. Confira que a outra ponta ouviu e que os contadores de quadros enviados e recebidos avançaram. Clique em **Encerrar**.
3. Ligue da segunda conta para a conta pareada. Confirme que apareceu **Chamada recebida**, clique em **Atender** e repita a fala nos dois sentidos.
4. Repita uma chamada de entrada usando **Recusar** e confira a transição no telefone.

Os testes automatizados exercitam o fluxo e o transporte com áudio sintético. A homologação com duas contas e o relay do WhatsApp depende do teste acima. O painel mostra quadros do canal de áudio, e a escuta na outra ponta confirma a entrega da voz.

## Interface do piloto

O `POST /call/pilot/ticket` usa o cabeçalho `apikey` habitual. O cliente abre `/call/pilot/socket` via WebSocket e envia `{"ticket":"..."}` como primeira mensagem. O ticket vale por 30 segundos, é consumido uma vez e fica preso à geração da instância. Um painel por vez controla a instância.

O servidor envia as fases e os contadores em JSON. O cliente envia `dial` com `number`, ou `answer`, `reject` e `hangup` com o `callId` anunciado na fase atual. O campo JSON se chama `action`. Mensagens binárias completas transportam áudio PCM mono, signed 16-bit little-endian, a 16 kHz, com 960 amostras por quadro. Encerrar o painel ou reiniciar a instância encerra uma chamada já assumida por ele.

MeowCaller está fixado em `27a3c6b18657` para manter o mesmo cliente Whatsmeow do fork. A revisão traz um adaptador que precisa ser instalado antes da conexão. Faça os testes de voz após atualizar o Whatsmeow ou a revisão do MeowCaller. [Código do MeowCaller](https://github.com/purpshell/meowcaller/tree/27a3c6b18657614c9ec2ed16dfc497eff11de6ec)
