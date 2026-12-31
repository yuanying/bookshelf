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
	"github.com/yuanying/bookshelf/internal/audience"
	"github.com/yuanying/bookshelf/internal/model"
	"github.com/yuanying/bookshelf/internal/reviews"
)

const (
	gatedIssuer   = "https://auth.fraction.jp"
	gatedAudience = "books.fraction.jp"
)

type protection struct {
	authors         audience.Authors
	readers         map[model.WriterID]string
	author          func(http.Handler) http.Handler
	web, files, mcp func(http.Handler) http.Handler
}

func gatedProtection(mapping, relay, workAuthors string, transport http.RoundTripper, residents string) (protection, error) {
	var protect protection
	if relay != "" && (!strings.HasPrefix(relay, "system:serviceaccount:") || strings.ContainsAny(relay, " \t\r\n")) {
		return protect, errors.New("MCP requires the relay ServiceAccount username")
	}
	authors, err := audience.ParseAuthors(workAuthors, relay)
	if err != nil {
		return protect, err
	}
	protect.authors = authors
	files := authors
	if residents != "" {
		var pairs []string
		protect.readers = map[model.WriterID]string{}
		seen := map[string]bool{}
		for entry := range strings.SplitSeq(residents, ",") {
			sub, rest, _ := strings.Cut(entry, "=")
			id, name, ok := strings.Cut(rest, "=")
			if !ok || !validDisplayName(name) || seen[strings.TrimSpace(name)] {
				return protect, errors.New("work readers require unique ServiceAccount=resident=display name entries")
			}
			name = strings.TrimSpace(name)
			seen[name] = true
			pairs = append(pairs, sub+"="+id)
			protect.readers[model.WriterID(id)] = name
		}
		files, err = audience.ParseAuthors(strings.Join(pairs, ","), relay)
		if err != nil {
			return protect, err
		}
		for sub, id := range authors {
			if files[sub] != id {
				return protect, errors.New("work readers must include the same ServiceAccount for every author")
			}
		}
	}
	writers := make(map[string]model.WriterID)
	keys := &gatedKeys{client: &http.Client{
		Transport:     transport,
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if len(authors) != 0 {
		protect.author = func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				author := authors[keys.subject(r)]
				if author == "" {
					unauthorized(w, r)
					return
				}
				next.ServeHTTP(w, r.WithContext(audience.WithViewer(r.Context(), author)))
			})
		}
	}
	protect.files = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sub := keys.subject(r)
			if sub == "" {
				unauthorized(w, r)
				return
			}
			viewer := files.FileViewer(sub, relay)
			if writers[sub] == audience.Owner {
				viewer = audience.Owner
			}
			next.ServeHTTP(w, r.WithContext(audience.WithViewer(r.Context(), viewer)))
		})
	}
	if mapping != "" {
		for pair := range strings.SplitSeq(mapping, ",") {
			sub, writer, ok := strings.Cut(pair, "=")
			if !ok || sub == "" || writer == "" || strings.ContainsAny(pair, " \t\r\n") || strings.Contains(writer, "=") || writers[sub] != "" {
				return protect, errors.New("gated writers must be unique subject=writer pairs separated by commas")
			}
			if files[sub] != "" {
				return protect, errors.New("a work resident cannot be a gated writer")
			}
			if sub == relay {
				return protect, errors.New("the MCP relay cannot be a gated writer")
			}
			writers[sub] = model.WriterID(writer)
		}
		protect.web = func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writer := writers[keys.subject(r)]
				if writer == "" {
					unauthorized(w, r)
					return
				}
				ctx := reviews.WithWriter(r.Context(), writer)
				if writer == audience.Owner {
					ctx = audience.WithViewer(ctx, writer)
				}
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		}
	}
	if relay != "" {
		protect.mcp = func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if keys.subject(r) != relay {
					unauthorized(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	return protect, nil
}

type gatedKeys struct {
	client      *http.Client
	mu          sync.Mutex
	keys        jose.JSONWebKeySet
	expires     time.Time
	nextRefresh time.Time
}

func (g *gatedKeys) subject(r *http.Request) string {
	values := r.Header.Values("Gated-Assertion")
	if len(values) != 1 {
		return ""
	}
	jws, err := jose.ParseSignedCompact(values[0], []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil {
		return ""
	}
	h := jws.Signatures[0].Protected
	if h.ExtraHeaders[jose.HeaderType] != "gated-assertion+jwt" || h.KeyID == "" {
		return ""
	}
	key := g.lookup(r.Context(), h.KeyID)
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
