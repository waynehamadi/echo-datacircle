package datacircle

import (
	"context"
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/waynehamadi/echo-datacircle/internal/route"
)

// ContextKey is the key Middleware sets its Client under, on each request's echo.Context.
const ContextKey = "github.com/waynehamadi/echo-datacircle"

// StatusClientClosedRequest is the status a route answers with when the visitor left before the API answered: the
// call is stopped and nothing is written.
const StatusClientClosedRequest = route.StatusClientClosedRequest

var shared = NewClient(nil)

// Middleware sets client on each request, read back by FromContext, then goes on. A nil client is one calling
// BaseURL with http.DefaultClient.
func Middleware(client *Client) echo.MiddlewareFunc {
	if client == nil {
		client = shared
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Set(ContextKey, client)
			return next(c)
		}
	}
}

// FromContext gives the Client Middleware set on the request, or one calling BaseURL with http.DefaultClient where
// none did. Pass it the request's context, c.Request().Context(), so its call stops when the visitor leaves.
func FromContext(c echo.Context) *Client {
	if client, ok := c.Get(ContextKey).(*Client); ok {
		return client
	}
	return shared
}

// Routes is what Register adds its routes to: an *echo.Echo or an *echo.Group.
type Routes interface {
	GET(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route
	HEAD(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route
}

// Register adds four routes to r, each answering one call of the API with its JSON from the app's own address: GET
// (and HEAD) /apis, /apis/:slug/best, /plans and /providers/:slug. Only the API's own query parameters are passed on.
// A call that fails returns HTTPError(err), which Echo's error handler answers in the API's status and words, as
// 404 {"error": "no API has the slug ...", "slugs": [...]}, a 429 with its Retry-After, an API down 502, past the
// Timeout 504. A nil client is one calling BaseURL with http.DefaultClient.
func Register(r Routes, client *Client) {
	if client == nil {
		client = shared
	}
	for _, rt := range route.All {
		h := handler(client, rt)
		r.GET(rt.Path, h)
		r.HEAD(rt.Path, h)
	}
}

func handler(client *Client, rt route.Route) echo.HandlerFunc {
	return func(c echo.Context) error {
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
		var e *Error
		if errors.As(err, &e) && e.RetryAfter != "" {
			c.Response().Header().Set("Retry-After", e.RetryAfter)
		}
		// Any error not an *Error is the request's own deadline, as Echo's ContextTimeout middleware sets, as it is.
		return HTTPError(err)
	}
}

// HTTPError gives what a route returns for err: for an *Error, an *echo.HTTPError holding it, which Echo's error
// handler answers in the API's status and words; any other error as it is.
func HTTPError(err error) error {
	var e *Error
	if !errors.As(err, &e) {
		return err
	}
	return &echo.HTTPError{Code: e.Status, Message: e, Internal: e}
}
