package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMintAgentEnrollmentToken(t *testing.T) {
	t.Parallel()

	expiresAt := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q", r.Method)
		}

		if r.URL.Path != "/api/v1/orgs/acme/agent-enrollment-tokens" {
			t.Errorf("path = %q", r.URL.Path)
		}

		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding body: %v", err)
		}

		if body["regionSlug"] != "dc1" || body["expiresIn"] != "1h" {
			t.Errorf("body = %v", body)
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"uid":       "0190f3a2-7c1d-7e3b-9a55-2f4f8a1b6c7d",
			"token":     "spe_0123456789abcdef",
			"region":    "@dc1",
			"expiresAt": expiresAt,
		})
	}))
	defer srv.Close()

	token, err := New(srv.URL, "acme", "pat_x", "test").MintAgentEnrollmentToken(context.Background(), Payload{
		"regionSlug": "dc1",
		"expiresIn":  "1h",
	})
	if err != nil {
		t.Fatal(err)
	}

	if token.UID != "0190f3a2-7c1d-7e3b-9a55-2f4f8a1b6c7d" || token.Token != "spe_0123456789abcdef" ||
		token.Region != "@dc1" || !token.ExpiresAt.Equal(expiresAt) {
		t.Errorf("token = %+v", token)
	}
}
