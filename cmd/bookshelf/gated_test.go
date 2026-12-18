package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yuanying/bookshelf/internal/reviews"
)

type jwksTransport func(*http.Request) (*http.Response, error)

func (f jwksTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func sign(key ed25519.PrivateKey, header, claims string) string {
	encode := base64.RawURLEncoding.EncodeToString
	input := encode([]byte(header)) + "." + encode([]byte(claims))
	return input + "." + encode(ed25519.Sign(key, []byte(input)))
}

func TestGatedOnlyAdmitsAssertionsForThisSiteAndMappedSubject(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	set := fmt.Sprintf(`{"keys":[{"kid":"one","alg":"EdDSA","kty":"OKP","crv":"Ed25519","use":"sig","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	transport := jwksTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://auth.fraction.jp/__gated/jwks.json" {
			return nil, fmt.Errorf("untrusted JWKS source %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(set))}, nil
	})
	protect, err := webProtection("github:alice=reader", transport)
	if err != nil {
		t.Fatal(err)
	}
	h := protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, reviews.Writer(r.Context()))
	}))
	header := `{"alg":"EdDSA","typ":"gated-assertion+jwt","kid":"one"}`
	now := time.Now().Unix()
	claims := func(at int64) string {
		return fmt.Sprintf(`{"iss":"https://auth.fraction.jp","sub":"github:alice","aud":"books.fraction.jp","iat":%d,"exp":%d}`, at, at+60)
	}
	valid := sign(key, header, claims(now))
	r := httptest.NewRequest("GET", "/api/search", nil)
	r.Header.Set("Gated-Assertion", valid)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != "reader" {
		t.Fatalf("authenticated writer: %d %s", w.Code, w.Body)
	}
	for name, token := range map[string]string{
		"missing":                       "",
		"malformed":                     "not-a-jwt",
		"signature":                     sign(other, header, claims(now)),
		"algorithm":                     sign(key, strings.Replace(header, "EdDSA", "HS256", 1), claims(now)),
		"type":                          sign(key, strings.Replace(header, "gated-assertion+jwt", "JWT", 1), claims(now)),
		"unknown kid":                   sign(key, strings.Replace(header, "one", "two", 1), claims(now)),
		"issuer":                        sign(key, header, strings.Replace(claims(now), "auth.fraction.jp", "elsewhere.example", 1)),
		"matches Host but not audience": sign(key, header, strings.Replace(claims(now), "books.fraction.jp", "example.com", 1)),
		"expired":                       sign(key, header, claims(now-120)),
		"future":                        sign(key, header, claims(now+120)),
		"missing iat":                   sign(key, header, strings.Replace(claims(now), "iat", "other", 1)),
		"missing exp":                   sign(key, header, strings.Replace(claims(now), "exp", "other", 1)),
		"unmapped":                      sign(key, header, strings.Replace(claims(now), "alice", "reader", 1)),
	} {
		r := httptest.NewRequest("GET", "https://example.com/api/search", nil)
		if token != "" {
			r.Header.Set("Gated-Assertion", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}
