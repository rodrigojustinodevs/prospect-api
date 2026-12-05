package postgres

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

type LeadRepo struct{ DB *DB }

const leadCols = `id, tipo, origem, etapa, nome, categoria, telefone, wa_id, site, endereco, place_id,
	ST_X(local::geometry), ST_Y(local::geometry), zona_id, avaliacao, total_avaliacoes, notas, cep,
	perfil_pet, atribuicao, optin_marketing, optin_em, enriquecido_em, criado_em, atualizado_em`

func nz(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func jsonOrNil(v any) ([]byte, error) {
	switch t := v.(type) {
	case *domain.PerfilPet:
		if t == nil {
			return nil, nil
		}
	case *domain.AtribuicaoCTWA:
		if t == nil {
			return nil, nil
		}
	}
	return json.Marshal(v)
}

func scanLead(row interface{ Scan(...any) error }) (*domain.Lead, error) {
	var (
		l                                         domain.Lead
		cat, tel, wa, site, end, place, zona, cep *string
		lng, lat                                  *float64
		perfil, atrib                             []byte
	)
	err := row.Scan(&l.ID, &l.Tipo, &l.Origem, &l.Etapa, &l.Nome, &cat, &tel, &wa, &site, &end, &place,
		&lng, &lat, &zona, &l.Avaliacao, &l.TotalAvaliacoes, &l.Notas, &cep,
		&perfil, &atrib, &l.OptInMarketing, &l.OptInEm, &l.EnriquecidoEm, &l.CriadoEm, &l.AtualizadoEm)
	if err != nil {
		return nil, mapErr(err)
	}
	l.Categoria = domain.Categoria(deref(cat))
	l.Telefone, l.WaID, l.Site, l.Endereco, l.PlaceID = deref(tel), deref(wa), deref(site), deref(end), deref(place)
	l.ZonaID, l.CEP = deref(zona), deref(cep)
	if lng != nil && lat != nil {
		l.Local = &domain.Point{Lng: *lng, Lat: *lat}
	}
	if len(perfil) > 0 {
		l.PerfilPet = &domain.PerfilPet{}
		if err := json.Unmarshal(perfil, l.PerfilPet); err != nil {
			return nil, err
		}
	}
	if len(atrib) > 0 {
		l.Atribuicao = &domain.AtribuicaoCTWA{}
		if err := json.Unmarshal(atrib, l.Atribuicao); err != nil {
			return nil, err
		}
	}
	return &l, nil
}

func (r *LeadRepo) Get(ctx context.Context, id string) (*domain.Lead, error) {
	return scanLead(r.DB.q(ctx).QueryRow(ctx, `SELECT `+leadCols+` FROM leads WHERE id = $1`, id))
}

func (r *LeadRepo) GetByWaID(ctx context.Context, waID string) (*domain.Lead, error) {
	return scanLead(r.DB.q(ctx).QueryRow(ctx, `SELECT `+leadCols+` FROM leads WHERE wa_id = $1`, waID))
}

func (r *LeadRepo) FindByTelefone(ctx context.Context, tel string) (*domain.Lead, error) {
	return scanLead(r.DB.q(ctx).QueryRow(ctx, `SELECT `+leadCols+` FROM leads WHERE telefone = $1 ORDER BY criado_em LIMIT 1`, tel))
}

func (r *LeadRepo) Create(ctx context.Context, l *domain.Lead) error {
	err := r.DB.q(ctx).QueryRow(ctx, `
		INSERT INTO leads (tipo, origem, etapa, nome, categoria, telefone, wa_id, endereco, zona_id, notas)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, criado_em, atualizado_em`,
		l.Tipo, l.Origem, l.Etapa, l.Nome, nz(string(l.Categoria)), nz(l.Telefone), nz(l.WaID),
		nz(l.Endereco), nz(l.ZonaID), l.Notas,
	).Scan(&l.ID, &l.CriadoEm, &l.AtualizadoEm)
	return mapErr(err)
}

func (r *LeadRepo) List(ctx context.Context, f port.LeadFilter) ([]domain.Lead, error) {
	var (
		where []string
		args  []any
	)
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.ZonaID != "" {
		add("zona_id = ?", f.ZonaID)
	}
	if f.Etapa != "" {
		add("etapa = ?", f.Etapa)
	}
	if f.Tipo != "" {
		add("tipo = ?", f.Tipo)
	}
	sql := `SELECT ` + leadCols + ` FROM leads`
	if len(where) > 0 {
		sql += ` WHERE ` + strings.Join(where, " AND ")
	}
	args = append(args, f.Limit)
	sql += ` ORDER BY atualizado_em DESC LIMIT $` + strconv.Itoa(len(args))

	rows, err := r.DB.q(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []domain.Lead{}
	for rows.Next() {
		l, err := scanLead(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

func (r *LeadRepo) Update(ctx context.Context, l *domain.Lead) error {
	perfil, err := jsonOrNil(l.PerfilPet)
	if err != nil {
		return err
	}
	atrib, err := jsonOrNil(l.Atribuicao)
	if err != nil {
		return err
	}
	err = r.DB.q(ctx).QueryRow(ctx, `
		UPDATE leads SET etapa = $2, nome = $3, telefone = $4, site = $5, avaliacao = $6,
		       total_avaliacoes = $7, notas = $8, cep = $9, perfil_pet = $10, atribuicao = $11,
		       optin_marketing = $12, optin_em = $13, enriquecido_em = $14,
		       categoria = $15, wa_id = $16, endereco = $17, zona_id = $18::uuid, atualizado_em = now()
		WHERE id = $1
		RETURNING atualizado_em`,
		l.ID, l.Etapa, l.Nome, nz(l.Telefone), nz(l.Site), l.Avaliacao, l.TotalAvaliacoes, l.Notas,
		nz(l.CEP), perfil, atrib, l.OptInMarketing, l.OptInEm, l.EnriquecidoEm,
		nz(string(l.Categoria)), nz(l.WaID), nz(l.Endereco), nz(l.ZonaID),
	).Scan(&l.AtualizadoEm)
	return mapErr(err)
}

func (r *LeadRepo) UpsertPlace(ctx context.Context, l *domain.Lead) (bool, error) {
	var lng, lat *float64
	if l.Local != nil {
		lng, lat = &l.Local.Lng, &l.Local.Lat
	}
	var created bool
	// xmax = 0 → linha inserida agora. Etapa/notas/enriquecimento existentes são preservados.
	err := r.DB.q(ctx).QueryRow(ctx, `
		INSERT INTO leads (tipo, origem, etapa, nome, categoria, endereco, place_id, local, zona_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7,
		        CASE WHEN $8::float8 IS NULL THEN NULL
		             ELSE ST_SetSRID(ST_MakePoint($8, $9), 4326)::geography END,
		        $10)
		ON CONFLICT (place_id) WHERE place_id IS NOT NULL DO UPDATE
		   SET nome = EXCLUDED.nome, endereco = EXCLUDED.endereco, local = EXCLUDED.local,
		       zona_id = COALESCE(leads.zona_id, EXCLUDED.zona_id), atualizado_em = now()
		RETURNING id, etapa, criado_em, atualizado_em, (xmax = 0)`,
		l.Tipo, l.Origem, l.Etapa, l.Nome, nz(string(l.Categoria)), nz(l.Endereco), l.PlaceID,
		lng, lat, nz(l.ZonaID),
	).Scan(&l.ID, &l.Etapa, &l.CriadoEm, &l.AtualizadoEm, &created)
	return created, mapErr(err)
}

func (r *LeadRepo) UpsertWaID(ctx context.Context, l *domain.Lead) error {
	perfil, err := jsonOrNil(l.PerfilPet)
	if err != nil {
		return err
	}
	atrib, err := jsonOrNil(l.Atribuicao)
	if err != nil {
		return err
	}
	err = r.DB.q(ctx).QueryRow(ctx, `
		INSERT INTO leads (tipo, origem, etapa, nome, telefone, wa_id, cep, perfil_pet, atribuicao,
		                   optin_marketing, optin_em)
		VALUES ('b2c', $1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (wa_id) WHERE wa_id IS NOT NULL DO UPDATE
		   SET etapa = EXCLUDED.etapa, nome = EXCLUDED.nome, cep = EXCLUDED.cep,
		       perfil_pet = EXCLUDED.perfil_pet, atribuicao = EXCLUDED.atribuicao,
		       optin_marketing = EXCLUDED.optin_marketing, optin_em = EXCLUDED.optin_em,
		       atualizado_em = now()
		RETURNING id, criado_em, atualizado_em`,
		l.Origem, l.Etapa, l.Nome, nz(l.Telefone), l.WaID, nz(l.CEP), perfil, atrib,
		l.OptInMarketing, l.OptInEm,
	).Scan(&l.ID, &l.CriadoEm, &l.AtualizadoEm)
	return mapErr(err)
}

type ProcessedRepo struct{ DB *DB }

func (r *ProcessedRepo) MarkProcessed(ctx context.Context, eventID, eventType string) (bool, error) {
	tag, err := r.DB.q(ctx).Exec(ctx,
		`INSERT INTO eventos_processados (id, tipo) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`,
		eventID, eventType)
	if err != nil {
		return false, mapErr(err)
	}
	return tag.RowsAffected() == 1, nil
}
