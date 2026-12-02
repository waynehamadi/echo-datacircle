// Package echo5 is Echo v5 middleware for Datacircle's open API: find the best GTM APIs.
//
// Middleware gives each request a datacircle.Client making the API's four calls, and Register answers them from the
// app's own address. Package datacircle, github.com/waynehamadi/echo-datacircle, is the client and the same middleware
// for Echo v4. The API needs no key: https://api.datacircle.dev/v1. More at https://datacircle.dev
package echo5

import (
	"context"
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
	datacircle "github.com/waynehamadi/echo-datacircle"
	"github.com/waynehamadi/echo-datacircle/internal/route"
)

// ContextKey is the key Middleware sets its Client under, on each request's echo.Context.
const ContextKey = datacircle.ContextKey

// StatusClientClosedRequest is the status a route answers with when the visitor left before the API answered: the
// call is stopped and nothing is written.
const StatusClientClosedRequest = route.StatusClientClosedRequest

var shared = datacircle.NewClient(nil)

// Middleware sets client on each request, read back by FromContext, then goes on. A nil client is one calling
// datacircle.BaseURL with http.DefaultClient.
func Middleware(client *datacircle.Client) echo.MiddlewareFunc {
	if client == nil {
		client = shared
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Set(ContextKey, client)
			return next(c)
		}
	}
}

// FromContext gives the Client Middleware set on the request, or one calling datacircle.BaseURL with
// http.DefaultClient where none did. Pass it the request's context, c.Request().Context(), so its call stops when the
// visitor leaves.
func FromContext(c *echo.Context) *datacircle.Client {
	if client, ok := c.Get(ContextKey).(*datacircle.Client); ok {
		return client
	}
	return shared
}

// Routes is what Register adds its routes to: an *echo.Echo or an *echo.Group.
type Routes interface {
	GET(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) echo.RouteInfo
	HEAD(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) echo.RouteInfo
}

// Register adds four routes to r, each answering one call of the API with its JSON from the app's own address: GET
// (and HEAD) /apis, /apis/:slug/best, /plans and /providers/:slug. Only the API's own query parameters are passed on.
// A call that fails returns its *datacircle.Error, which Echo's error handler answers in the API's status and words,
// as 404 {"error": "no API has the slug ...", "slugs": [...]}, a 429 with its Retry-After, an API down 502, past the
// Timeout 504. A nil client is one calling datacircle.BaseURL with http.DefaultClient.
func Register(r Routes, client *datacircle.Client) {
	if client == nil {
		client = shared
	}
	for _, rt := range route.All {
		h := handler(client, rt)
		r.GET(rt.Path, h)
		r.HEAD(rt.Path, h)
	}
}

func handler(client *datacircle.Client, rt route.Route) echo.HandlerFunc {
	return func(c *echo.Context) error {
		req := c.Request()
		ctx := req.Context()
		body, err := client.Raw(ctx, rt.API(route.Slug(c.Param("slug"), req)), rt.Query(c.QueryParam))
		if errors.Is(ctx.Err(), context.Canceled) {
			// The visitor left: a provider's answer can be many megabytes, and no one reads it.
			return c.NoContent(StatusClientClosedRequest)
		}
		if err == nil {
			return c.JSONBlob(http.StatusOK, body)
		}
		var e *datacircle.Error
		if errors.As(err, &e) && e.RetryAfter != "" {
			c.Response().Header().Set("Retry-After", e.RetryAfter)
		}
		// An *Error answers in its status and words through Echo's error handler. Any other is the request's own
		// deadline, as Echo's ContextTimeout middleware sets, as it is.
		return err
	}
}
