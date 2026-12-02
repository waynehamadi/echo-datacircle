# echo-datacircle

Find the best GTM APIs. We benchmark all the GTM APIs and we put the results on our website. GTM means go-to-market. GTM APIs are the APIs sales and marketing teams use.

Our website: https://datacircle.dev

This Go module is Echo middleware. The middleware gives each request a Datacircle client. The client calls Datacircle's open API at https://api.datacircle.dev/v1. You need no key and no account.

| Method | What the method gives | Call |
| --- | --- | --- |
| `ListAPIs(ctx)` | Every GTM API on Datacircle, with the API's slug, number of plans, number of providers and best plan | `GET /apis` |
| `BestPlans(ctx, slug, &BestPlansOptions{Limit})` | One API's plans, best score out of 100 first. Each plan comes with a rank and a price per 1,000 calls | `GET /apis/{slug}/best` |
| `SearchPlans(ctx, &SearchOptions{API, Query, Sort, Limit, Offset})` | Plans that match a provider or plan name, on all APIs or on one API. You can sort them by score, provider or price | `GET /plans` |
| `Provider(ctx, slug, &ProviderOptions{Plans})` | The APIs a provider sells, and the provider's rank on each API | `GET /providers/{slug}` |

`Register` adds four routes to your app. The routes answer `GET /apis`, `GET /apis/{slug}/best`, `GET /plans` and `GET /providers/{slug}` from your app's own address. The module works on Echo v4.12 or later, with Go 1.21 or later. For Echo v5, see [Echo v5](#echo-v5) below.

## Install

```bash
go get github.com/waynehamadi/echo-datacircle
```

## Add the middleware

```go
package main

import (
	"net/http"

	"github.com/labstack/echo/v4"
	datacircle "github.com/waynehamadi/echo-datacircle"
)

func main() {
	e := echo.New()
	e.Use(datacircle.Middleware(nil))

	e.GET("/best/:slug", func(c echo.Context) error {
		best, err := datacircle.FromContext(c).BestPlans(c.Request().Context(), c.Param("slug"),
			&datacircle.BestPlansOptions{Limit: 3})
		if err != nil {
			return datacircle.HTTPError(err)
		}
		return c.JSON(http.StatusOK, best)
	})

	e.Logger.Fatal(e.Start(":8080"))
}
```

`GET /best/email-finder` answers with the three best plans to find a person's work email. Each plan has a rank, a provider, a score, a price per 1,000 emails and a page on datacircle.dev.

Pass `c.Request().Context()` to each method. Then the call stops when the visitor leaves.

## Add the routes

```go
datacircle.Register(e.Group("/datacircle"), nil)
```

| Path on your app | Datacircle API call |
| --- | --- |
| `GET /datacircle/apis` | `GET /apis` |
| `GET /datacircle/apis/:slug/best?limit=3` | `GET /apis/{slug}/best` |
| `GET /datacircle/plans?api=&query=&sort=&limit=&offset=` | `GET /plans` |
| `GET /datacircle/providers/:slug?plans=best` | `GET /providers/{slug}` |

The routes pass on the Datacircle API's JSON unchanged. The routes drop any query parameter unknown to the Datacircle API. `Register` takes a group or the `*echo.Echo`.

## Echo v5

```bash
go get github.com/waynehamadi/echo-datacircle/echo5
```

```go
package main

import (
	"net/http"

	"github.com/labstack/echo/v5"
	datacircle "github.com/waynehamadi/echo-datacircle"
	"github.com/waynehamadi/echo-datacircle/echo5"
)

func main() {
	e := echo.New()
	e.Use(echo5.Middleware(nil))
	echo5.Register(e.Group("/datacircle"), nil)

	e.GET("/best/:slug", func(c *echo.Context) error {
		best, err := echo5.FromContext(c).BestPlans(c.Request().Context(), c.Param("slug"),
			&datacircle.BestPlansOptions{Limit: 3})
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, best)
	})

	if err := e.Start(":8080"); err != nil {
		e.Logger.Error("server stopped", "error", err)
	}
}
```

The `echo5` package gives Echo v5 the `Middleware`, `FromContext` and `Register` functions. The client and the client's types stay in the `datacircle` package. Echo v5 needs Go 1.25 or later. Return the client's error unchanged: Echo v5 answers with the error's status and the API's message.

## Errors

A call that fails gives a `*datacircle.Error`. The routes return the error to Echo's error handler. Echo then answers with the error's status and the API's message. `GET /datacircle/apis/bright-data/best` answers with a 404 and the list of every API slug:

```json
{"error": "no API has the slug bright-data", "slugs": ["linkedin-profile", "people-enrichment", "..."]}
```

| Case | Status |
| --- | --- |
| The API refuses the call, like an unknown slug or a limit over 50 | The API's own 400 or 404 |
| More than 60 calls in a minute from your server | 429 with the API's `Retry-After`. The routes first wait the API's time and retry once |
| The API fails or can't be reached | 502 |
| No answer within `Timeout` | 504 |

On Echo v4, return `datacircle.HTTPError(err)` from your own routes. Echo v4's error handler reads only an `*echo.HTTPError`. `HTTPError` wraps the client's error in an `*echo.HTTPError`. To send your own answer, read the error with `errors.As`:

```go
e.GET("/plans/:slug", func(c echo.Context) error {
	best, err := datacircle.FromContext(c).BestPlans(c.Request().Context(), c.Param("slug"), nil)
	var de *datacircle.Error
	if errors.As(err, &de) {
		return c.JSON(de.Status, map[string]string{"error": de.Message})
	}
	if err != nil {
		return err // the visitor left
	}
	return c.JSON(http.StatusOK, best.Plans)
})
```

`de.APIStatus` is the API's status. `de.Body` is the API's answer. On a 429, `de.RetryAfter` holds the API's `Retry-After`. Your own error handler and your request logger get the error too. A visitor can leave before the answer comes. The routes then stop the call and write nothing. Echo's request logger shows a 499. Echo's `ContextTimeout` middleware stops the call too and answers with a 503.

## Options

```go
client := datacircle.NewClient(&datacircle.Options{
	Timeout:    10 * time.Second,        // per call, the wait on a 429 too
	HTTPClient: &http.Client{},          // your own client, for a proxy or a test
	BaseURL:    "https://api.datacircle.dev/v1",
})
e.Use(datacircle.Middleware(client))
datacircle.Register(e.Group("/datacircle"), client)
```

Pass `nil` for the defaults: `http.DefaultClient` and no timeout. The client asks for gzip. Some responses are over 10 MB unzipped.

To call the API outside Echo, use the client alone:

```go
client := datacircle.NewClient(nil)
apis, err := client.ListAPIs(context.Background())
```

Each `Plan` has the plan's main keys as fields. `plan.Raw` holds the whole plan, unchanged from the API.

## Ask for less

`Provider(ctx, slug, nil)` gives every plan of the provider on each API. For a big provider, the answer is many megabytes. Pass `&datacircle.ProviderOptions{Plans: "best"}` to get the provider's best plan on each API. Pass `Plans: "none"` to get the ranks alone. Over HTTP, add `?plans=best` or `?plans=none` to the URL.

## Links

- Datacircle: https://datacircle.dev
- The API's spec: https://api.datacircle.dev/v1/openapi.json
- The meaning of each key in a plan: https://datacircle.dev/fields

## License

MIT
