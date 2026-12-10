package studio

import (
	"net/url"
	"testing"
)

func TestValidateRequestAcceptsRouteTable(t *testing.T) {
	cases := []struct {
		method, path string
		query        url.Values
		body         string
	}{
		{method: "GET", path: "/studios/keys/self"},
		{method: "GET", path: "/studios/apps/steam/import", query: url.Values{"steamID": {"1234560"}}},
		{method: "POST", path: "/studios/s/apps", body: `{"name":"Star Drift"}`},
		{method: "GET", path: "/studios/s/apps/a"},
		{method: "PATCH", path: "/studios/s/apps/a", body: `{"shortDescription":"A roguelike in orbit."}`},
		{method: "GET", path: "/studios/s/apps/a/tags"},
		{method: "POST", path: "/studios/s/apps/a/tags", body: `["22222222-2222-4222-8222-222222222222"]`},
		{method: "DELETE", path: "/studios/s/apps/a/tags", body: `["11111111-1111-4111-8111-111111111111"]`},
		{method: "GET", path: "/studios/s/apps/a/external-links"},
		{method: "POST", path: "/studios/s/apps/a/external-links", body: `[{"type":"website","link":"https://stardrift.example"}]`},
		{method: "PATCH", path: "/studios/s/apps/a/external-links", body: `[{"id":"33333333-3333-4333-8333-333333333333","type":"website","link":"https://stardrift.example"}]`},
		{method: "DELETE", path: "/studios/s/apps/a/external-links", body: `["33333333-3333-4333-8333-333333333333"]`},
		{method: "GET", path: "/studios/s/apps/a/requirements"},
		{method: "POST", path: "/studios/s/apps/a/requirements", body: `[{"osCode":"windows","reqType":"minimum","osDescription":"Windows 10"}]`},
		{method: "GET", path: "/studios/s/apps/a/media"},
		{method: "POST", path: "/studios/s/apps/a/media", body: `{"screenshots":[{"id":"8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e","fileExt":"png","contentType":"image/png","displayOrder":0}]}`},
		{method: "DELETE", path: "/studios/s/apps/a/media", body: `["8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e"]`},
		{method: "POST", path: "/studios/s/apps/a/media/parts", body: `{"mediaId":"8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e","uploadId":"up-1","partNumbers":[1]}`},
		{method: "POST", path: "/studios/s/apps/a/media/complete", body: `{"mediaIds":["8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e"]}`},
		{method: "GET", path: "/apps/tags"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			if err := ValidateRequest(tc.method, tc.path, tc.query, []byte(tc.body)); err != nil {
				t.Fatal(err)
			}
		})
	}
	err := ValidateRequest("PATCH", "/studios/s/apps/a", nil, []byte(`{"steamId":12}`))
	if err == nil {
		t.Fatal("PATCH accepted steamId, which is outside the upload description")
	}
	if err := ValidateRequest("GET", "/studios/apps/steam/import", nil, nil); err == nil {
		t.Fatal("steam import accepted a request without steamID")
	}
}
