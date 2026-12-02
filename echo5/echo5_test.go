package echo5

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	datacircle "github.com/waynehamadi/echo-datacircle"
)

// stand is a stand-in for the API: each call is recorded, and answer says what it gives.
type stand struct {
	mu     sync.Mutex
	calls  []*http.Request
	answer func(w http.ResponseWriter, r *http.Request, n int)
	srv    *httptest.Server
}

func newStand(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, n int)) *stand {
	s := &stand{answer: answer}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls = append(s.calls, r)
		n := len(s.calls)
		s.mu.Unlock()
		s.answer(w, r, n)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *stand) last() *http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[len(s.calls)-1]
}

func (s *stand) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

// gzipped writes body packed when the call asks for gzip, as the API does.
func gzipped(w http.ResponseWriter, r *http.Request, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(status)
		zw := gzip.NewWriter(w)
		zw.Write([]byte(body))
		zw.Close()
		return
	}
	w.WriteHeader(status)
	w.Write([]byte(body))
}

const (
	apisBody     = `[{"api":"Employee email","slug":"email-finder","plans":5473,"providers":300,"sheetPage":"https://datacircle.dev/email-finder-api-pricing","bestPage":"https://datacircle.dev/best-email-finder-api","best":{"provider":"GetProspect","plan":"Growth 50k","score":84.2,"perThousand":7.98}}]`
	planJSON     = `{"provider":"GetProspect","api":"Employee email","plan":"Growth 50k","rank":1,"score":84.2,"perThousand":7.98,"billing":"monthly","pay":399,"currency":"USD","page":"https://datacircle.dev/getprospect-growth-50k"}`
	bestBody     = `{"api":"Employee email","slug":"email-finder","total":5473,"plans":[` + planJSON + `]}`
	plansBody    = `{"total":326,"offset":5,"plans":[` + planJSON + `]}`
	providerBody = `{"provider":"Bright Data","slug":"bright-data","website":"https://brightdata.com","apis":[{"api":"Employee profile","slug":"linkedin-profile","rank":87,"planCount":3,"plans":[` + planJSON + `]}]}`
	notFound     = `{"error": "no API has the slug nope", "slugs": ["email-finder", "domain-whois"]}`
)

// api answers as the API does on each path.
func api(w http.ResponseWriter, r *http.Request, _ int) {
	switch {
	case r.URL.Path == "/apis":
		gzipped(w, r, 200, apisBody)
	case r.URL.Path == "/apis/email-finder/best":
		gzipped(w, r, 200, bestBody)
	case strings.HasPrefix(r.URL.Path, "/apis/") && strings.HasSuffix(r.URL.Path, "/best"):
		gzipped(w, r, 404, notFound)
	case r.URL.Path == "/plans" && r.URL.Query().Get("limit") == "abc":
		gzipped(w, r, 400, `{"error": "limit must be a whole number"}`)
	case r.URL.Path == "/plans":
		gzipped(w, r, 200, plansBody)
	case r.URL.Path == "/providers/bright-data":
		gzipped(w, r, 200, providerBody)
	default:
		gzipped(w, r, 404, `{"error": "no provider has this slug"}`)
	}
}

// app is an Echo app with the routes under /datacircle and a route of its own using the middleware's client.
func app(client *datacircle.Client) *echo.Echo {
	e := echo.New()
	e.Use(Middleware(client))
	e.GET("/own", func(c *echo.Context) error {
		best, err := FromContext(c).BestPlans(c.Request().Context(), c.QueryParam("slug"), &datacircle.BestPlansOptions{Limit: 1})
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]any{"first": best.Plans[0].Provider, "of": best.Total})
	})
	Register(e.Group("/datacircle"), client)
	return e
}

type answer struct {
	status int
	header http.Header
	body   string
}

func get(t *testing.T, method, url string) answer {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, string(b)}
}

// sameJSON says whether a and b are the same JSON, whatever their spacing.
func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

func client(base string, timeout time.Duration) *datacircle.Client {
	return datacircle.NewClient(&datacircle.Options{BaseURL: base, Timeout: timeout})
}

func TestRoutes(t *testing.T) {
	s := newStand(t, api)
	srv := httptest.NewServer(app(client(s.srv.URL, 0)))
	defer srv.Close()

	cases := []struct {
		path   string
		status int
		body   string
		asked  string
	}{
		{"/datacircle/apis?limit=3&x=1", 200, apisBody, "/apis?"},
		{"/datacircle/apis/email-finder/best?limit=2&sort=price", 200, bestBody, "/apis/email-finder/best?limit=2"},
		{"/datacircle/plans?api=email-finder&query=get+prospect&sort=price&limit=5&offset=5&plans=all&key=s",
			200, plansBody, "/plans?api=email-finder&limit=5&offset=5&query=get+prospect&sort=price"},
		{"/datacircle/plans?limit=2&limit=3&query=", 200, plansBody, "/plans?limit=2"},
		{"/datacircle/providers/bright-data?plans=best&limit=4", 200, providerBody, "/providers/bright-data?plans=best"},
		{"/datacircle/apis/nope/best", 404, notFound, "/apis/nope/best?"},
		// A slug is one segment on the API too, whether Echo gave it escaped (a raw path) or not.
		{"/datacircle/apis/a%20b%2Fc/best", 404, notFound, "/apis/a%20b%2Fc/best?"},
		{"/datacircle/apis/a%20b/best", 404, notFound, "/apis/a%20b/best?"},
		{"/datacircle/plans?limit=abc", 400, `{"error": "limit must be a whole number"}`, "/plans?limit=abc"},
		{"/datacircle/providers/nobody", 404, `{"error": "no provider has this slug"}`, "/providers/nobody?"},
	}
	for _, tc := range cases {
		a := get(t, "GET", srv.URL+tc.path)
		same := a.body == tc.body
		if tc.status != 200 {
			same = sameJSON(a.body, tc.body)
		}
		if a.status != tc.status || !same || !strings.HasPrefix(a.header.Get("Content-Type"), "application/json") {
			t.Fatalf("%s: %d %q %v", tc.path, a.status, a.body, a.header)
		}
		r := s.last()
		if asked := r.URL.EscapedPath() + "?" + r.URL.RawQuery; asked != tc.asked {
			t.Fatalf("%s asked %q, want %q", tc.path, asked, tc.asked)
		}
	}

	// HEAD answers as GET does, with no body.
	if a := get(t, "HEAD", srv.URL+"/datacircle/apis"); a.status != 200 || a.body != "" {
		t.Fatalf("HEAD: %+v", a)
	}
	// Other paths and methods aren't the routes'.
	before := s.count()
	for _, m := range []string{"GET /datacircle/apis/email-finder 404", "POST /datacircle/apis 405", "GET /datacircle/providers 404"} {
		parts := strings.SplitN(m, " ", 3)
		if a := get(t, parts[0], srv.URL+parts[1]); a.status != atoi(parts[2]) {
			t.Fatalf("%s: %+v", m, a)
		}
	}
	if s.count() != before {
		t.Fatalf("other paths called the API")
	}
	// The app's own route, through the middleware's client: its error returned answers in the API's status and words.
	if a := get(t, "GET", srv.URL+"/own?slug=email-finder"); a.status != 200 || !sameJSON(a.body, `{"first":"GetProspect","of":5473}`) {
		t.Fatalf("own route: %+v", a)
	}
	if a := get(t, "GET", srv.URL+"/own?slug=nope"); a.status != 404 || !sameJSON(a.body, notFound) {
		t.Fatalf("own route 404: %+v", a)
	}
}

func atoi(s string) int { var n int; json.Unmarshal([]byte(s), &n); return n }

func TestRouteFailures(t *testing.T) {
	cases := []struct {
		name       string
		answer     func(w http.ResponseWriter, r *http.Request, n int)
		timeout    time.Duration
		status     int
		body       string
		retryAfter string
	}{
		{"429 twice", func(w http.ResponseWriter, r *http.Request, n int) {
			w.Header().Set("Retry-After", "1")
			gzipped(w, r, 429, `{"error": "more than 60 calls in a minute"}`)
		}, 0, 429, `{"error": "more than 60 calls in a minute"}`, "1"},
		{"500", func(w http.ResponseWriter, r *http.Request, n int) { gzipped(w, r, 500, `{"error": "boom"}`) }, 0,
			502, `{"error":"datacircle: 500 Internal Server Error"}`, ""},
		{"HTML", func(w http.ResponseWriter, r *http.Request, n int) { w.Write([]byte("<html>")) }, 0,
			502, `{"error":"datacircle: 200 OK"}`, ""},
		{"4xx with no words", func(w http.ResponseWriter, r *http.Request, n int) {
			w.WriteHeader(403)
			w.Write([]byte("<html>no</html>"))
		}, 0, 403, `{"error":"403 Forbidden"}`, ""},
		{"no answer", func(w http.ResponseWriter, r *http.Request, n int) { <-r.Context().Done() }, 300 * time.Millisecond,
			504, `{"error":"datacircle: no answer in 300ms"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStand(t, tc.answer)
			var mu sync.Mutex
			var seen []error
			var statuses []int
			e := echo.New()
			// The app's logger sees the error and the status Echo's error handler answered with.
			e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{LogStatus: true, HandleError: true,
				LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
					mu.Lock()
					defer mu.Unlock()
					seen, statuses = append(seen, v.Error), append(statuses, v.Status)
					return nil
				}}))
			Register(e, client(s.srv.URL, tc.timeout))
			srv := httptest.NewServer(e)
			defer srv.Close()
			a := get(t, "GET", srv.URL+"/apis")
			if a.status != tc.status || !sameJSON(a.body, tc.body) || a.header.Get("Retry-After") != tc.retryAfter {
				t.Fatalf("%+v", a)
			}
			mu.Lock()
			defer mu.Unlock()
			var de *datacircle.Error
			if len(seen) != 1 || !errors.As(seen[0], &de) || de.Status != tc.status || statuses[0] != tc.status {
				t.Fatalf("logged: %v %v", seen, statuses)
			}
		})
	}

	// The API unreachable.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	srv := httptest.NewServer(app(client("http://"+addr, 0)))
	defer srv.Close()
	if a := get(t, "GET", srv.URL+"/datacircle/plans"); a.status != 502 || !strings.Contains(a.body, "connection refused") {
		t.Fatalf("refused: %+v", a)
	}
	if a := get(t, "HEAD", srv.URL+"/datacircle/plans"); a.status != 502 || a.body != "" {
		t.Fatalf("HEAD refused: %+v", a)
	}
}

func TestAppErrorHandler(t *testing.T) {
	// An app's own error handler gets the *datacircle.Error through errors.As.
	s := newStand(t, api)
	e := echo.New()
	e.HTTPErrorHandler = func(c *echo.Context, err error) {
		var de *datacircle.Error
		if errors.As(err, &de) {
			c.String(de.Status, "ours: "+de.Message)
			return
		}
		c.String(500, "other: "+err.Error())
	}
	Register(e.Group("/dc"), client(s.srv.URL, 0))
	srv := httptest.NewServer(e)
	defer srv.Close()
	if a := get(t, "GET", srv.URL+"/dc/apis/nope/best"); a.status != 404 || a.body != "ours: no API has the slug nope" {
		t.Fatalf("%+v", a)
	}
}

func TestContextTimeout(t *testing.T) {
	// The request's own deadline, from Echo's ContextTimeout middleware, is its error as it is: that middleware's 503.
	hang := newStand(t, func(w http.ResponseWriter, r *http.Request, n int) { <-r.Context().Done() })
	e := echo.New()
	e.Use(middleware.ContextTimeout(300 * time.Millisecond))
	Register(e, client(hang.srv.URL, 0))
	srv := httptest.NewServer(e)
	defer srv.Close()
	start := time.Now()
	if a := get(t, "GET", srv.URL+"/apis"); a.status != 503 || time.Since(start) > 3*time.Second {
		t.Fatalf("%+v", a)
	}
}

func TestVisitorGoneStopsTheCall(t *testing.T) {
	stopped := make(chan struct{})
	s := newStand(t, func(w http.ResponseWriter, r *http.Request, n int) {
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(10 * time.Second):
		}
	})
	logged := make(chan int, 1)
	e := echo.New()
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{LogStatus: true, HandleError: true,
		LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
			logged <- v.Status
			return nil
		}}))
	Register(e.Group("/datacircle"), client(s.srv.URL, 0))
	srv := httptest.NewServer(e)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/datacircle/providers/bright-data", nil)
	if _, err := http.DefaultClient.Do(req); err == nil {
		t.Fatal("answered")
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("the API's call went on after the visitor left")
	}
	select {
	case status := <-logged:
		if status != StatusClientClosedRequest {
			t.Fatalf("logged %d", status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing logged")
	}
}

func TestMiddlewareClients(t *testing.T) {
	mine := client("http://127.0.0.1:1", 0)
	var got []*datacircle.Client
	e := echo.New()
	e.GET("/none", func(c *echo.Context) error { got = append(got, FromContext(c)); return nil })
	e.GET("/mine", func(c *echo.Context) error { got = append(got, FromContext(c)); return nil }, Middleware(mine))
	e.GET("/nil", func(c *echo.Context) error { got = append(got, FromContext(c)); return nil }, Middleware(nil))
	for _, p := range []string{"/none", "/mine", "/nil"} {
		e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	if len(got) != 3 || got[0] != shared || got[1] != mine || got[2] != shared || ContextKey != datacircle.ContextKey {
		t.Fatalf("%v", got)
	}
}
