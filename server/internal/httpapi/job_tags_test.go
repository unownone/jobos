package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestJobTagsAPI(t *testing.T) {
	client, base, csrf := onboardClient(t)
	for _, d := range []string{`{"name":"salary","value_type":"int"}`, `{"name":"remote","value_type":"boolean"}`, `{"name":"note","value_type":"string"}`} {
		r := postJSON(t, client, base+"/api/job-tags", d, csrf)
		if r.StatusCode != 201 {
			t.Fatalf("definition: %d %s", r.StatusCode, readBody(r))
		}
		r.Body.Close()
	}
	r := postJSON(t, client, base+"/api/job-tags", `{"name":"salary","value_type":"string"}`, csrf)
	if r.StatusCode != 409 {
		t.Fatalf("type conflict: %d", r.StatusCode)
	}
	r.Body.Close()
	for _, body := range []string{`{"id":"one","company":"One","title":"Engineer"}`, `{"id":"two","company":"Two","title":"Engineer"}`} {
		r = postJSON(t, client, base+"/api/jobs", body, csrf)
		if r.StatusCode != 201 {
			t.Fatalf("job: %d %s", r.StatusCode, readBody(r))
		}
		r.Body.Close()
	}
	r = putBody(t, client, base+"/api/jobs/one/tags", "application/json", `{"tags":[{"name":"salary","value_type":"int","value":100},{"name":"remote","value_type":"boolean","value":false},{"name":"note","value_type":"string","value":null}]}`, csrf)
	if r.StatusCode != 200 {
		t.Fatalf("tags: %d %s", r.StatusCode, readBody(r))
	}
	r.Body.Close()
	r = putBody(t, client, base+"/api/jobs/two/tags", "application/json", `{"tags":[{"name":"salary","value_type":"int","value":20}]}`, csrf)
	if r.StatusCode != 200 {
		t.Fatalf("tags: %d %s", r.StatusCode, readBody(r))
	}
	r.Body.Close()
	r = putBody(t, client, base+"/api/jobs/one/tags", "application/json", `{"tags":[{"name":"salary","value_type":"int","value":"100"}]}`, csrf)
	if r.StatusCode != 422 {
		t.Fatalf("invalid: %d %s", r.StatusCode, readBody(r))
	}
	r.Body.Close()
	r, err := client.Get(base + "/api/jobs?tag=salary&sort_tag=salary&dir=asc")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
		Matched int `json:"matched"`
	}
	if err = json.NewDecoder(r.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if got.Matched != 2 || len(got.Jobs) != 2 || got.Jobs[0].ID != "two" {
		t.Fatalf("sort: %#v", got)
	}
	r, err = client.Get(base + "/api/jobs?tag=remote")
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusOK {
		t.Fatal(r.StatusCode)
	}
	body := readBody(r)
	if body == "" {
		t.Fatal("empty response")
	}
}
