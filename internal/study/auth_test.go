package study

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyReviewedRelayCanReachMCP(t *testing.T) {
	const subject = "system:serviceaccount:house:relay"
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("bookshelf-sa\n"), 0600); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var review struct {
			APIVersion, Kind string
			Spec             struct {
				Token     string
				Audiences []string
			}
		}
		if r.Method != "POST" || r.URL.Path != "/apis/authentication.k8s.io/v1/tokenreviews" || r.Header.Get("Authorization") != "Bearer bookshelf-sa" ||
			json.NewDecoder(r.Body).Decode(&review) != nil || review.APIVersion != "authentication.k8s.io/v1" || review.Kind != "TokenReview" ||
			len(review.Spec.Audiences) != 1 || review.Spec.Audiences[0] != "bookshelf" {
			t.Error("invalid TokenReview request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		user, audience, authenticated := subject, "bookshelf", true
		switch review.Spec.Token {
		case "relay":
		case "different-sa":
			user += "-other"
		case "different-audience":
			audience += "-other"
		case "unavailable":
			w.WriteHeader(http.StatusForbidden)
		default:
			authenticated = false
		}
		_, _ = fmt.Fprintf(w, `{"status":{"authenticated":%t,"user":{"username":%q},"audiences":[%q]}}`, authenticated, user, audience)
	}))
	defer api.Close()
	reviewer := tokenReviewer{client: api.Client(), api: api.URL, tokenFile: tokenFile, subject: subject, audience: "bookshelf"}
	h := reviewer.protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		auth string
		want int
	}{
		{"", 401}, {"Basic relay", 401}, {"Bearer invalid", 401}, {"Bearer different-sa", 401},
		{"Bearer different-audience", 401}, {"Bearer unavailable", 401}, {"Bearer relay", 204},
	} {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%q: got %d, want %d", tc.auth, w.Code, tc.want)
		}
	}
}
