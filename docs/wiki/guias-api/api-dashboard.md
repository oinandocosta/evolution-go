# Dashboard de instâncias

Abra **Dashboard** no Evolution GO Manager para consultar a operação das instâncias. A página utiliza a sessão do Manager no endereço do servidor.

## Situação atual

O painel mostra as instâncias cadastradas, conectadas, desconectadas depois de pareadas e ainda sem pareamento. Exibe os canais configurados e as instâncias habilitadas para o piloto de voz. Filtre a lista pelo nome ou status. **Exportar instâncias** baixa a lista filtrada em CSV.

## Histórico

O EvoGo guarda uma amostra com o total de instâncias e conexões a cada 15 minutos no PostgreSQL de usuários. O período de 24 horas agrupa por hora. Os períodos de 7 e 30 dias agrupam por dia. Cada intervalo mostra sua última amostra. A série começa ao instalar esta versão, e pontos sem coleta aparecem como lacunas.

O quadro de chamadas contabiliza ligações registradas pela sessão de controle do piloto depois que elas terminam. O período usa o início de cada chamada. O relatório conta direções, fase ativa observada e tempo entre conexão e encerramento. Chamadas feitas fora do piloto ficam fora desse relatório. O histórico armazena dados operacionais sem números, contatos, áudio ou tokens.

**Exportar histórico** baixa o período selecionado em CSV. As colunas de conexões ficam vazias nos intervalos sem amostra.

## API

Envie a chave **global** em `apikey`. O grupo **Dashboard** do Swagger e do API Tester apresenta os parâmetros e o esquema de cada resposta.

| Rota | Resposta |
| --- | --- |
| `GET /dashboard/api/overview` | Horário da consulta, versão, totais e instâncias com status e canais |
| `GET /dashboard/api/history?range=7d` | Intervalos com amostras e totais de chamadas. Aceita `24h`, `7d` e `30d`. O padrão é `7d`. |

`samples: 0` indica um intervalo sem coleta. O histórico pode ficar indisponível (`503`) enquanto a visão atual continua acessível. As respostas usam datas ISO 8601. A fronteira horária ou diária usa o fuso do servidor.
