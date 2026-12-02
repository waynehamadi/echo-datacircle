// Package route is the API's four calls as Echo routes, shared by the Echo v5 and v4 packages.
package route

import (
	"net/http"
	"net/url"
)

// StatusClientClosedRequest is the status a route answers with when the visitor left before the API answered.
const StatusClientClosedRequest = 499

// Route is one call of the API as an Echo route.
type Route struct {
	// Path is the route's path on the app, in Echo's syntax.
	Path string
	// API is the call's path on the API, given the route's :slug.
	API func(slug string) string
	// Keys are the call's own query parameters, the only ones passed on.
	Keys []string
}

// All is the four calls.
var All = []Route{
	{"/apis", func(string) string { return "/apis" }, nil},
	{"/apis/:slug/best", func(slug string) string { return "/apis/" + url.PathEscape(slug) + "/best" }, []string{"limit"}},
	{"/plans", func(string) string { return "/plans" }, []string{"api", "query", "sort", "limit", "offset"}},
	{"/providers/:slug", func(slug string) string { return "/providers/" + url.PathEscape(slug) }, []string{"plans"}},
}

// Query is the call's own parameters from the visitor's, the first value of each, the empty ones dropped.
func (r Route) Query(get func(key string) string) url.Values {
	q := url.Values{}
	for _, key := range r.Keys {
		if v := get(key); v != "" {
			q.Set(key, v)
		}
	}
	return q
}

// Slug is the :slug Echo gave, unescaped. Echo routes on the request's raw path when it has one, as for a%2Fb, and
// gives its parameters still escaped then.
func Slug(param string, r *http.Request) string {
	if r.URL.RawPath != "" {
		if s, err := url.PathUnescape(param); err == nil {
			return s
		}
	}
	return param
}
