package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The override wire format is PascalCase (the server serializes the model
// struct directly) while the create request is lowercase.
func TestOnCallOverridePascalCase(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/orgs/acme/on-call-schedules/s1/overrides" {
			t.Errorf("path = %q", r.URL.Path)
		}

		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotBody)

			_ = json.NewEncoder(w).Encode(map[string]any{
				"UID": "o1", "ScheduleUID": "s1", "UserUID": "u1",
				"StartAt": "2027-01-10T00:00:00Z", "EndAt": "2027-01-11T00:00:00Z",
				"Reason": "cover", "CreatedByUID": "admin", "CreatedAt": "2026-12-15T00:00:00Z",
			})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
				"UID": "o1", "ScheduleUID": "s1", "UserUID": "u1",
				"StartAt": "2027-01-10T00:00:00Z", "EndAt": "2027-01-11T00:00:00Z",
				"Reason": "cover", "CreatedByUID": "admin", "CreatedAt": "2026-12-15T00:00:00Z",
			}}})
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "acme", "t", "test")

	created, err := c.CreateOnCallOverride(context.Background(), "s1", Payload{
		"userUid": "u1", "startAt": "2027-01-10T00:00:00Z", "endAt": "2027-01-11T00:00:00Z", "reason": "cover",
	})
	if err != nil {
		t.Fatal(err)
	}

	if created.UID != "o1" || created.ScheduleUID != "s1" || created.UserUID != "u1" || created.CreatedByUID == nil {
		t.Errorf("created = %+v", created)
	}

	for _, key := range []string{"userUid", "startAt", "endAt", "reason"} {
		if _, ok := gotBody[key]; !ok {
			t.Errorf("create request is missing %q: %v", key, gotBody)
		}
	}

	overrides, err := c.ListOnCallOverrides(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}

	if len(overrides) != 1 || overrides[0].UID != "o1" || overrides[0].Reason == nil ||
		*overrides[0].Reason != "cover" {
		t.Errorf("overrides = %+v", overrides)
	}
}

func TestEscalationPolicyRoundTrip(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/escalation-policies/p1") || r.Method != http.MethodGet {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"uid": "p1", "name": "pol", "repeatMax": 3, "repeatAfterSeconds": 600,
			"stepCount": 1,
			"steps": []map[string]any{{
				"uid": "s1", "position": 0, "delaySeconds": 30,
				"targets": []map[string]any{{"uid": "t1", "type": "all_admins", "position": 0}},
			}},
		})
	}))
	defer srv.Close()

	policy, err := New(srv.URL, "acme", "t", "test").GetEscalationPolicy(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}

	if policy.UID != "p1" || policy.RepeatMax != 3 || policy.RepeatAfterSeconds == nil ||
		len(policy.Steps) != 1 || len(policy.Steps[0].Targets) != 1 ||
		policy.Steps[0].Targets[0].TargetUID != nil {
		t.Errorf("policy = %+v", policy)
	}
}
