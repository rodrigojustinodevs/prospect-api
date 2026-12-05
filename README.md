# chowpet-prospect-api

API + worker em Go para **prospecção por zona** (Google Places) e **funil de leads** B2B/B2C da Chowpet.
Contrato: [`chowpet-contracts`](../chowpet-contracts) (`openapi/prospect-api.yaml` e `events/schemas`).

## Primeiro uso

```bash
make deps          # go mod tidy → gera go.sum (commit ele)
make test          # unit tests (domínio, casos de uso, adapter Places com httptest)
make test-integration   # PostGIS via docker; testa repositórios e transação
cp .env.example .env && make migrate && make run-api   # e, em outro terminal: make run-worker
```

> `go.sum` não está versionado ainda: rode `make deps` antes do primeiro build/commit.

## Arquitetura

```
cmd/
  api/       HTTP (painel)                     ┐
  worker/    asynq (buscas, enriquecimento)    ├─ mesmo binário-imagem, 3 entrypoints
  migrate/   goose (migrations embutidas)      ┘
internal/
  domain/    Lead, Zona, Busca, geometria (grade, quadtree, point-in-polygon) — só stdlib
  port/      interfaces: repositórios, FonteProspeccao, JobQueue, UnitOfWork, Clock
  usecase/   Zonas, Buscas, Leads, Eventos — só stdlib
  adapter/
    http/      chi + DTOs do OpenAPI + problem+json (RFC 9457)
    postgres/  pgx v5 + PostGIS; UnitOfWork via tx no context
    places/    Google Places API (New) REST, rate limit, retry 429/5xx
    queue/     asynq (Redis)
    events/    consumidor Redis Streams (chowpet.events) com reclaim e DLQ
  app/       composition root (DI manual)
  config/    env vars
```

Regra de dependência: `adapter → usecase → port → domain`. Nada em `domain`/`usecase` importa SQL, HTTP ou SDK.

## Como a busca por zona funciona

1. O painel envia um **polígono GeoJSON** (bairro) → `POST /v1/zonas`. O limite é `60 km²` por zona, para controlar o custo.
2. `POST /v1/zonas/{id}/buscas {categoria}` → cria a busca e enfileira `busca:executar`.
3. O worker cobre o polígono com uma **grade de células** (`BUSCA_CELL_SIZE_M`, padrão 1,5 km) e descarta as células que não o intersectam.
4. Para cada célula: Text Search com `locationRestriction.rectangle`. A API entrega **no máximo 60 resultados** (3 páginas). Se ainda houver página, a célula está **saturada** e é dividida em 4 (quadtree, até `BUSCA_MAX_DEPTH`).
5. Resultados fora do polígono (point-in-polygon) ou `CLOSED_PERMANENTLY` são descartados. Os demais recebem upsert por `place_id`, sem sobrescrever a etapa e as notas de leads que já existem.
6. `POST /v1/leads/{id}/enriquecer` chama o **Place Details** só para os leads que você aprovou.

### Custo (field masks)

| Chamada | Campos | SKU |
|---|---|---|
| Busca | `id, displayName, formattedAddress, location, types, businessStatus` | Text Search **Pro** |
| Enriquecimento | `nationalPhoneNumber, internationalPhoneNumber, websiteUri, rating, userRatingCount` | Place Details **Enterprise** |

Telefone, site e rating disparam o SKU Enterprise, por isso ficam fora da busca em massa. Configure **orçamento e quotas** no Google Cloud Console antes de rodar.

## Eventos do agent

O worker consome o stream `chowpet.events` (grupo `prospect-api`):

- **Idempotência:** `eventos_processados` é gravado na **mesma transação** do efeito, o que dá efeito exatamente-uma-vez sobre uma entrega at-least-once. Teste: reentregar `lead.convertido` não transforma o comprador em recorrente.
- **Falha transitória:** a mensagem fica pendente e é reprocessada via `XCLAIM` depois de `EVENTS_CLAIM_IDLE`.
- **Evento inválido** (schema, versão, tipo) ou **N entregas falhadas** → `chowpet.events.dlq` + ACK.
- **Atribuição first-touch:** `origem` e `ctwa_clid` só são definidos na primeira vez.
- **Opt-in:** eventos fora de ordem são resolvidos por `occurred_at`.
- **`lead.contato_resultado`:** registra nas notas se a Charlote conseguiu mandar o 1º contato. Se falhou, o lead volta para `novo`.

## Comandos para o agent (Charlote)

`POST /v1/leads/{id}/contato-agente` valida o lead (precisa estar em `novo` e ter telefone; B2C também precisa de opt-in), move para `contatado`, anota e publica `lead.contato_solicitado` no stream `AGENT_STREAM` (`chowpet.agent`). O `XADD` acontece depois de gravar o lead (o agent responde rápido e o worker precisa ver a etapa já salva). Se o Redis falhar, a mudança é desfeita e a API responde 500. O `PATCH` de etapa continua sem efeito colateral (é o que o painel usa no contato manual via wa.me).

## Endpoints

Todos sob `Authorization: Bearer $API_TOKEN`, exceto `/healthz` e `/readyz`.

| Método | Rota |
|---|---|
| GET/POST | `/v1/zonas` |
| POST | `/v1/zonas/{id}/buscas` |
| GET | `/v1/buscas/{id}` |
| GET | `/v1/leads?zona_id&etapa&tipo&limit` |
| PATCH | `/v1/leads/{id}` (`etapa`, `notas`; o funil valida a transição) |
| POST | `/v1/leads/{id}/enriquecer` |
| POST | `/v1/leads/{id}/contato-agente` (Charlote manda o 1º contato; 202) |

## Fora do escopo (de propósito)

- **Scraping de Google Maps/Instagram:** viola os ToS e, para pessoa física, a LGPD. Novas fontes entram como adapters de `port.FonteProspeccao`, por exemplo Instagram Hashtag Search, que exige App Review.
- **Contato a frio por WhatsApp:** a Cloud API exige opt-in. O primeiro contato B2B é manual, e o painel registra a etapa.
- **Geocodificar o CEP do lead B2C:** fica para depois, como um `port.Geocoder`.
