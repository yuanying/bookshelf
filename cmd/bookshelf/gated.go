package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

const (
	gatedIssuer   = "https://auth.fraction.jp"
	gatedAudience = "books.fraction.jp"
)

func webProtection(mapping string, transport http.RoundTripper) (func(http.Handler) http.Handler, error) {
	if mapping == "" {
		return nil, nil
	}
	writers := make(map[string]model.WriterID)
	for pair := range strings.SplitSeq(mapping, ",") {
		sub, writer, ok := strings.Cut(pair, "=")
		if !ok || sub == "" || writer == "" || strings.ContainsAny(pair, " \t\r\n") || strings.Contains(writer, "=") || writers[sub] != "" {
			return nil, errors.New("gated writers must be unique subject=writer pairs separated by commas")
		}
		writers[sub] = model.WriterID(writer)
	}
	keys := &gatedKeys{client: &http.Client{
		Transport:     transport,
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var writer model.WriterID
			if values := r.Header.Values("Gated-Assertion"); len(values) == 1 {
				writer = writers[keys.subject(r.Context(), values[0])]
			}
			if writer == "" {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
				return
			}
			next.ServeHTTP(w, r.WithContext(reviews.WithWriter(r.Context(), writer)))
		})
	}, nil
}

type gatedKeys struct {
	client      *http.Client
	mu          sync.Mutex
	keys        jose.JSONWebKeySet
	expires     time.Time
	nextRefresh time.Time
}

func (g *gatedKeys) subject(ctx context.Context, assertion string) string {
	jws, err := jose.ParseSignedCompact(assertion, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil {
		return ""
	}
	h := jws.Signatures[0].Protected
	if h.ExtraHeaders[jose.HeaderType] != "gated-assertion+jwt" || h.KeyID == "" {
		return ""
	}
	key := g.lookup(ctx, h.KeyID)
	if key == nil {
		return ""
	}
	payload, err := jws.Verify(key)
	if err != nil {
		return ""
	}
	var c struct {
		Issuer   string `json:"iss"`
		Subject  string `json:"sub"`
		Audience string `json:"aud"`
		IssuedAt int64  `json:"iat"`
		Expires  int64  `json:"exp"`
	}
	if json.Unmarshal(payload, &c) != nil || c.Issuer != gatedIssuer || c.Audience != gatedAudience {
		return ""
	}
	now := time.Now().Unix()
	if c.Expires <= now || c.IssuedAt <= 0 || c.IssuedAt > now+10 || c.Expires <= c.IssuedAt || c.Expires-c.IssuedAt > 60 {
		return ""
	}
	return c.Subject
}

func (g *gatedKeys) lookup(ctx context.Context, kid string) ed25519.PublicKey {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	keys := g.keys.Key(kid)
	if !now.Before(g.expires) || len(keys) == 0 {
		if now.Before(g.nextRefresh) {
			return nil
		}
		g.nextRefresh = now.Add(15 * time.Second)
		set, err := g.fetch(context.WithoutCancel(ctx))
		if err != nil {
			log.Printf("fetch gated JWKS: %v", err)
			return nil
		}
		g.keys = set
		g.expires = now.Add(5 * time.Minute)
		keys = set.Key(kid)
	}
	if len(keys) != 1 || keys[0].Use != "sig" || keys[0].Algorithm != string(jose.EdDSA) {
		return nil
	}
	key, _ := keys[0].Key.(ed25519.PublicKey)
	return key
}

func (g *gatedKeys) fetch(ctx context.Context) (jose.JSONWebKeySet, error) {
	var set jose.JSONWebKeySet
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gatedIssuer+"/__gated/jwks.json", nil)
	if err != nil {
		return set, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return set, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return set, errors.New("gated JWKS unavailable")
	}
	const maxJWKS = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKS+1))
	if err != nil {
		return set, err
	}
	if len(data) > maxJWKS {
		return set, errors.New("gated JWKS too large")
	}
	err = json.Unmarshal(data, &set)
	return set, err
}
