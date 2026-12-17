package httpapi

import (
	"net/http"
	"testing"
)

func TestLegacyInviteRedemptionRetired(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	for method, path := range map[string]string{"GET": "/api/join/legacy", "POST": "/api/auth/join"} {
		req, _ := http.NewRequest(method, ts.URL+path, nil)
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 && res.StatusCode != 405 {
			t.Fatalf("%s returned %d", path, res.StatusCode)
		}
	}
	for _, tool := range toolCatalog() {
		switch tool["name"] {
		case "list_invites", "create_invite", "revoke_invite":
			t.Fatal(tool)
		}
	}
}
