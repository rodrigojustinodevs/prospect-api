-- +goose Up
CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE zonas (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    nome       text NOT NULL,
    cidade     text NOT NULL,
    poligono   geometry(Polygon, 4326) NOT NULL CHECK (ST_IsValid(poligono)),
    area_km2   double precision NOT NULL,
    criada_em  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cidade, nome)
);
CREATE INDEX zonas_poligono_gix ON zonas USING gist (poligono);

CREATE TABLE buscas (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    zona_id         uuid NOT NULL REFERENCES zonas (id) ON DELETE CASCADE,
    categoria       text NOT NULL,
    status          text NOT NULL,
    celulas_total   int  NOT NULL DEFAULT 0,
    celulas_feitas  int  NOT NULL DEFAULT 0,
    leads_novos     int  NOT NULL DEFAULT 0,
    erro            text NOT NULL DEFAULT '',
    criada_em       timestamptz NOT NULL DEFAULT now(),
    concluida_em    timestamptz
);
CREATE INDEX buscas_zona_idx ON buscas (zona_id, criada_em DESC);

CREATE TABLE leads (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tipo              text NOT NULL CHECK (tipo IN ('b2b', 'b2c')),
    origem            text NOT NULL,
    etapa             text NOT NULL,
    nome              text NOT NULL,
    categoria         text,
    telefone          text,
    wa_id             text,
    site              text,
    endereco          text,
    place_id          text,
    local             geography(Point, 4326),
    zona_id           uuid REFERENCES zonas (id) ON DELETE SET NULL,
    avaliacao         double precision,
    total_avaliacoes  int,
    notas             text NOT NULL DEFAULT '',
    cep               char(8),
    perfil_pet        jsonb,
    atribuicao        jsonb,
    optin_marketing   boolean,
    optin_em          timestamptz,
    enriquecido_em    timestamptz,
    criado_em         timestamptz NOT NULL DEFAULT now(),
    atualizado_em     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX leads_place_id_uq ON leads (place_id) WHERE place_id IS NOT NULL;
CREATE UNIQUE INDEX leads_wa_id_uq    ON leads (wa_id)    WHERE wa_id IS NOT NULL;
CREATE INDEX leads_zona_etapa_idx     ON leads (zona_id, etapa);
CREATE INDEX leads_tipo_etapa_idx     ON leads (tipo, etapa, atualizado_em DESC);
CREATE INDEX leads_local_gix          ON leads USING gist (local);

CREATE TABLE eventos_processados (
    id             uuid PRIMARY KEY,
    tipo           text NOT NULL,
    processado_em  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE eventos_processados;
DROP TABLE leads;
DROP TABLE buscas;
DROP TABLE zonas;
