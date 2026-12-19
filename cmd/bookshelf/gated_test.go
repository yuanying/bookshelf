package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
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

const assertionHeader = `{"alg":"EdDSA","typ":"gated-assertion+jwt","kid":"one"}`

func testGated(t *testing.T) (ed25519.PrivateKey, jwksTransport) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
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
	return key, transport
}

func TestGatedOnlyAdmitsAssertionsForThisSiteAndMappedSubject(t *testing.T) {
	key, transport := testGated(t)
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	protect, err := gatedProtection("github:alice=reader", "", transport)
	if err != nil {
		t.Fatal(err)
	}
	h := protect.web(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, reviews.Writer(r.Context()))
	}))
	header := assertionHeader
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

func TestGatedRejectsNonServiceAccountRelay(t *testing.T) {
	if _, err := gatedProtection("", "github:yuanying", nil); err == nil {
		t.Fatal("accepted a GitHub account as the MCP relay")
	}
}

func TestGatedRejectsRelayInWebWriters(t *testing.T) {
	const relay = "system:serviceaccount:natsumi:mcp-relay"
	if _, err := gatedProtection(relay+"=reader", relay, nil); err == nil {
		t.Fatal("accepted the MCP relay as a web writer")
	}
}

func TestGatedSeparatesRelayResidentAndWebWriter(t *testing.T) {
	const relay = "system:serviceaccount:natsumi:mcp-relay"
	key, transport := testGated(t)
	protect, err := gatedProtection("github:yuanying=yuanying", relay, transport)
	if err != nil {
		t.Fatal(err)
	}
	idx, _ := downloadShelf(t, map[string]string{
		"yukkuri/db/raw/1.html":        "<table><tr><td><img src=\"icoBadge\"></td><td>anko7</td><td><a>海</a></td><td></td><td></td><td></td><td><a>A</a></td><td>7</td><td></td><td></td><td></td><td></td><td></td><td>24/03/01 12:34:56</td></tr></table>",
		"yukkuri/db/ss/00/7/index.txt": "YQ==",
	})
	h := newHandler(idx, nil, protect, "https://books.fraction.jp/files")
	assertion := func(subject string) string {
		now := time.Now().Unix()
		return sign(key, assertionHeader, fmt.Sprintf(`{"iss":"https://auth.fraction.jp","sub":%q,"aud":"books.fraction.jp","iat":%d,"exp":%d}`, subject, now, now+60))
	}
	const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"relay","version":"1"}}}`
	const search = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search","arguments":{}}}`
	post := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://books.fraction.jp/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Gated-Assertion", token)
		if body != initialize {
			r.Header.Set("Kutara-Resident", "mana")
			r.Header.Set("Kutara-Room", "study")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const resident = "system:serviceaccount:natsumi:mana"
	t.Run("resident can only download with a valid assertion", func(t *testing.T) {
		const file = "/files/items/yukkuri:7.epub"
		for _, tc := range []struct {
			path, token string
			status      int
		}{
			{file, assertion(resident), 200}, {file, assertion("github:yuanying"), 200},
			{file, "invalid", 401}, {"/api/search", assertion(resident), 401},
		} {
			r := httptest.NewRequest("GET", tc.path, nil)
			r.Header.Set("Gated-Assertion", tc.token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Errorf("%s = %d, want %d", tc.path, w.Code, tc.status)
			}
		}
	})
	t.Run("resident downloads the bundle selected through the relay", func(t *testing.T) {
		w := post(assertion(relay), `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"bundle_url","arguments":{"collection":"yukkuri","query":"海","rank_from":1,"rank_to":1}}}`)
		var reply struct {
			Result struct{ StructuredContent struct{ URL string } }
		}
		if json.Unmarshal(w.Body.Bytes(), &reply) != nil || !strings.HasPrefix(reply.Result.StructuredContent.URL, "https://books.fraction.jp/files/bundle.epub?") {
			t.Fatal(w.Body)
		}
		r := httptest.NewRequest("GET", reply.Result.StructuredContent.URL, nil)
		r.Header.Set("Gated-Assertion", assertion(resident))
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "PK") || w.Header().Get("Content-Type") != "application/epub+zip" {
			t.Fatalf("bundle = %d %s", w.Code, w.Body)
		}
	})
	t.Run("relay initializes without resident headers", func(t *testing.T) {
		w := post(assertion(relay), initialize)
		var reply struct {
			Result struct{ ProtocolVersion string }
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Result.ProtocolVersion != "2025-11-25" {
			t.Fatalf("initialize: %d %s", w.Code, w.Body)
		}
	})
	t.Run("relay can search for a study resident", func(t *testing.T) {
		w := post(assertion(relay), search)
		var reply struct {
			Result struct {
				StructuredContent struct {
					Items []struct{ Files []map[string]string }
				}
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Result.StructuredContent.Items) != 1 {
			t.Fatalf("tools/call: %d %s", w.Code, w.Body)
		}
		files := reply.Result.StructuredContent.Items[0].Files
		if len(files) != 1 || len(files[0]) != 2 || files[0]["format"] != "epub" || files[0]["url"] != "https://books.fraction.jp/files/items/yukkuri:7.epub" {
			t.Fatal(files)
		}
	})
	t.Run("resident headers cannot authorize a web writer or another service account", func(t *testing.T) {
		for _, subject := range []string{"github:yuanying", resident} {
			if w := post(assertion(subject), search); w.Code != http.StatusUnauthorized {
				t.Errorf("%s tools/call: %d %s", subject, w.Code, w.Body)
			}
		}
	})
	t.Run("resident headers cannot authorize a forged relay assertion", func(t *testing.T) {
		forged := strings.Split(assertion(relay), ".")
		forged[2] = base64.RawURLEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
		if w := post(strings.Join(forged, "."), search); w.Code != http.StatusUnauthorized {
			t.Fatalf("forged tools/call: %d %s", w.Code, w.Body)
		}
	})
	t.Run("relay cannot use the web API", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/api/search", nil)
		r.Header.Set("Gated-Assertion", assertion(relay))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("GET /api/search: %d %s", w.Code, w.Body)
		}
	})
}
