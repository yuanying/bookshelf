package study

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type tokenReviewer struct {
	client            *http.Client
	api, tokenFile    string
	audience, subject string
}

func inCluster(audience, subject string) (*tokenReviewer, error) {
	if audience == "" || !strings.HasPrefix(subject, "system:serviceaccount:") || strings.ContainsAny(audience+subject, " \t\r\n") {
		return nil, errors.New("MCP requires an audience and the relay ServiceAccount username")
	}
	const dir = "/var/run/secrets/kubernetes.io/serviceaccount/"
	ca, err := os.ReadFile(dir + "ca.crt")
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid Kubernetes CA")
	}
	return &tokenReviewer{
		client: &http.Client{
			Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}},
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		api: "https://kubernetes.default.svc", tokenFile: dir + "token",
		audience: audience, subject: subject,
	}, nil
}

func (v *tokenReviewer) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Values("Authorization")
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if len(auth) != 1 || !ok || token == "" || !v.verify(r.Context(), token) {
			http.Error(w, "relay authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (v *tokenReviewer) verify(ctx context.Context, token string) bool {
	sa, err := os.ReadFile(v.tokenFile)
	if err != nil || len(bytes.TrimSpace(sa)) == 0 {
		return false
	}
	const version = "authentication.k8s.io/v1"
	body, err := json.Marshal(map[string]any{
		"apiVersion": version, "kind": "TokenReview",
		"spec": map[string]any{"token": token, "audiences": []string{v.audience}},
	})
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.api+"/apis/"+version+"/tokenreviews", bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(sa)))
	resp, err := v.client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return false
	}
	var review struct {
		Status struct {
			Authenticated bool
			Error         string
			Audiences     []string
			User          struct{ Username string }
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || json.Unmarshal(data, &review) != nil {
		return false
	}
	s := review.Status
	return s.Authenticated && s.Error == "" && s.User.Username == v.subject && len(s.Audiences) == 1 && s.Audiences[0] == v.audience
}
