// Package places implementa port.FonteProspeccao com o Google Places API (New), via REST.
package places

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/time/rate"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

const (
	defaultBaseURL = "https://places.googleapis.com/v1"
	pageSize       = 20
	maxPages       = 3 // Text Search (New) entrega no máximo 60 resultados por consulta

	// Só campos dos SKUs Essentials/Pro. Telefone, site e rating disparam Enterprise → ficam no Details.
	searchFieldMask  = "places.id,places.displayName,places.formattedAddress,places.location,places.types,places.businessStatus,nextPageToken"
	detailsFieldMask = "nationalPhoneNumber,internationalPhoneNumber,websiteUri,rating,userRatingCount"
)

type Client struct {
	APIKey     string
	BaseURL    string
	HTTP       *http.Client
	Limiter    *rate.Limiter
	MaxRetries int
}

func New(apiKey string, qps float64) *Client {
	return &Client{
		APIKey:     apiKey,
		BaseURL:    defaultBaseURL,
		HTTP:       &http.Client{Timeout: 15 * time.Second},
		Limiter:    rate.NewLimiter(rate.Limit(qps), 1),
		MaxRetries: 4,
	}
}

var _ port.FonteProspeccao = (*Client)(nil)

type latLng struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type searchReq struct {
	TextQuery           string `json:"textQuery"`
	LanguageCode        string `json:"languageCode"`
	RegionCode          string `json:"regionCode"`
	PageSize            int    `json:"pageSize"`
	PageToken           string `json:"pageToken,omitempty"`
	LocationRestriction struct {
		Rectangle struct {
			Low  latLng `json:"low"`
			High latLng `json:"high"`
		} `json:"rectangle"`
	} `json:"locationRestriction"`
}

type place struct {
	ID          string `json:"id"`
	DisplayName struct {
		Text string `json:"text"`
	} `json:"displayName"`
	FormattedAddress         string   `json:"formattedAddress"`
	Location                 latLng   `json:"location"`
	Types                    []string `json:"types"`
	BusinessStatus           string   `json:"businessStatus"`
	NationalPhoneNumber      string   `json:"nationalPhoneNumber"`
	InternationalPhoneNumber string   `json:"internationalPhoneNumber"`
	WebsiteURI               string   `json:"websiteUri"`
	Rating                   *float64 `json:"rating"`
	UserRatingCount          *int     `json:"userRatingCount"`
}

type searchResp struct {
	Places        []place `json:"places"`
	NextPageToken string  `json:"nextPageToken"`
}

func (c *Client) Buscar(ctx context.Context, query string, cell domain.BBox) ([]port.PlaceResult, bool, error) {
	req := searchReq{TextQuery: query, LanguageCode: "pt-BR", RegionCode: "BR", PageSize: pageSize}
	req.LocationRestriction.Rectangle.Low = latLng{cell.Min.Lat, cell.Min.Lng}
	req.LocationRestriction.Rectangle.High = latLng{cell.Max.Lat, cell.Max.Lng}

	var out []port.PlaceResult
	for page := 0; page < maxPages; page++ {
		var resp searchResp
		if err := c.do(ctx, http.MethodPost, c.BaseURL+"/places:searchText", searchFieldMask, req, &resp); err != nil {
			return nil, false, err
		}
		for _, p := range resp.Places {
			out = append(out, port.PlaceResult{
				PlaceID:  p.ID,
				Nome:     p.DisplayName.Text,
				Endereco: p.FormattedAddress,
				Local:    domain.Point{Lng: p.Location.Longitude, Lat: p.Location.Latitude},
				Tipos:    p.Types,
				Status:   p.BusinessStatus,
			})
		}
		if resp.NextPageToken == "" {
			return out, false, nil
		}
		req.PageToken = resp.NextPageToken
	}
	// Ainda havia página depois do teto: a célula tem mais lugares do que a API entrega.
	return out, true, nil
}

func (c *Client) Detalhes(ctx context.Context, placeID string) (*port.PlaceDetails, error) {
	u := c.BaseURL + "/places/" + url.PathEscape(placeID) + "?languageCode=pt-BR&regionCode=BR"
	var p place
	if err := c.do(ctx, http.MethodGet, u, detailsFieldMask, nil, &p); err != nil {
		return nil, err
	}
	tel := p.InternationalPhoneNumber
	if tel == "" {
		tel = p.NationalPhoneNumber
	}
	return &port.PlaceDetails{Telefone: tel, Site: p.WebsiteURI, Avaliacao: p.Rating, TotalAvaliacoes: p.UserRatingCount}, nil
}

// APIError é retornado para respostas não-2xx que não valem retry.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("places: http %d: %s", e.Status, e.Body) }

func retryable(status int) bool { return status == http.StatusTooManyRequests || status >= 500 }

func (c *Client) do(ctx context.Context, method, u, fieldMask string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<attempt)*250*time.Millisecond + time.Duration(rand.Int64N(int64(250*time.Millisecond)))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
		}
		if err := c.Limiter.Wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Goog-Api-Key", c.APIKey)
		req.Header.Set("X-Goog-FieldMask", fieldMask)

		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		if resp.StatusCode/100 == 2 {
			return json.Unmarshal(data, out)
		}
		apiErr := &APIError{Status: resp.StatusCode, Body: truncate(string(data), 512)}
		if !retryable(resp.StatusCode) {
			return apiErr
		}
		lastErr = apiErr
		if ra, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && ra > 0 && ra < 60 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(ra) * time.Second):
			}
		}
	}
	return errors.Join(errors.New("places: tentativas esgotadas"), lastErr)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
