package echo5

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	datacircle "github.com/waynehamadi/echo-datacircle"
)

// TestLive calls the API itself, through an Echo v5 app on 127.0.0.1: DATACIRCLE_LIVE=1 go test -run Live
func TestLive(t *testing.T) {
	if os.Getenv("DATACIRCLE_LIVE") != "1" {
		t.Skip("DATACIRCLE_LIVE=1 calls the API")
	}
	srv := httptest.NewServer(app(datacircle.NewClient(&datacircle.Options{Timeout: time.Minute})))
	defer srv.Close()
	var count int
	for _, tc := range []struct {
		path   string
		status int
		check  func(map[string]any, []any) bool
	}{
		{"/datacircle/apis", 200, func(_ map[string]any, a []any) bool { count = len(a); return len(a) > 50 }},
		{"/datacircle/apis/email-finder/best?limit=2", 200, func(o map[string]any, _ []any) bool {
			return len(o["plans"].([]any)) == 2 && o["slug"] == "email-finder"
		}},
		{"/datacircle/plans?query=bright+data&sort=price&limit=3", 200, func(o map[string]any, _ []any) bool {
			return len(o["plans"].([]any)) == 3
		}},
		{"/datacircle/providers/bright-data?plans=none", 200, func(o map[string]any, _ []any) bool {
			first := o["apis"].([]any)[0].(map[string]any)
			_, has := first["plans"]
			return o["slug"] == "bright-data" && !has
		}},
		{"/datacircle/apis/no-such-api/best", 404, func(o map[string]any, _ []any) bool {
			return o["error"] == "no API has the slug no-such-api" && len(o["slugs"].([]any)) == count
		}},
		{"/datacircle/plans?limit=0", 400, func(o map[string]any, _ []any) bool { return o["error"] != "" }},
		{"/own?slug=email-finder", 200, func(o map[string]any, _ []any) bool { return o["first"] != "" && o["of"].(float64) > 100 }},
		{"/own?slug=no-such-api", 404, func(o map[string]any, _ []any) bool { return len(o["slugs"].([]any)) == count }},
	} {
		a := get(t, "GET", srv.URL+tc.path)
		var o map[string]any
		var arr []any
		if strings.HasPrefix(a.body, "[") {
			json.Unmarshal([]byte(a.body), &arr)
		} else {
			json.Unmarshal([]byte(a.body), &o)
		}
		if a.status != tc.status || !tc.check(o, arr) {
			t.Fatalf("%s: %d %.300s", tc.path, a.status, a.body)
		}
		t.Logf("GET %s: %d, %d bytes: %.120s", tc.path, a.status, len(a.body), a.body)
	}
}
