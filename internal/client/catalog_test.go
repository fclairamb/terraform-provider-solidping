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

func TestSetAndDeleteRegionKey(t *testing.T) {
	t.Parallel()

	const recipient = "age1pq1testrecipient"
	createdAt := time.Date(2027, 2, 3, 4, 5, 6, 0, time.UTC)

	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)

		if r.URL.Path != "/api/v1/orgs/acme/private-regions/dc1/region-key" {
			t.Errorf("path = %q", r.URL.Path)
		}

		switch r.Method {
		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decoding body: %v", err)
			}

			if body["recipient"] != recipient || body["force"] != true {
				t.Errorf("body = %v", body)
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"recipient":   recipient,
				"fingerprint": "0123456789abcdef",
				"createdAt":   createdAt,
			})
		case http.MethodDelete:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"deleted"}`))
		default:
			t.Errorf("unexpected method %q", r.Method)
		}
	}))
	defer srv.Close()

	api := New(srv.URL, "acme", "pat_x", "test")

	key, err := api.SetRegionKey(context.Background(), "dc1", recipient, true)
	if err != nil {
		t.Fatal(err)
	}

	if key.Recipient != recipient || key.Fingerprint != "0123456789abcdef" || !key.CreatedAt.Equal(createdAt) {
		t.Errorf("key = %+v", key)
	}

	if err := api.DeleteRegionKey(context.Background(), "dc1"); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 2 || calls[0] != "PUT /api/v1/orgs/acme/private-regions/dc1/region-key" ||
		calls[1] != "DELETE /api/v1/orgs/acme/private-regions/dc1/region-key" {
		t.Errorf("calls = %v", calls)
	}
}
