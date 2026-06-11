# KLAR — Usage Guide

KLAR is a self-healing API middleware. It intercepts HTTP calls to external APIs, catches failures (wrong field names, changed params, type mismatches), repairs the request automatically, and retries — all within the same round-trip. Your existing code does not need to change.

---

## Three ways to use KLAR

| Mode | What changes | Best for |
|---|---|---|
| **A · Transport** | One field on `http.Client` | Go — zero type changes anywhere |
| **B · Wrap** | One constructor call | Go — slightly more explicit |
| **C · Proxy server** | Point URL to `localhost:8080` | Any language, browser, curl |

---

## Mode A — Transport (Go, zero type changes)

`klar.Transport` implements `http.RoundTripper`. Set it as `.Transport` on your existing `*http.Client` and nothing else in your codebase needs to change — the field type stays `*http.Client`, every method call stays identical.

```go
import "github.com/thevindu/mcp-gateway/klar"

// Before — your existing code, untouched
client := &http.Client{Timeout: 10 * time.Second}

// After — add one field, that's it
client := &http.Client{
    Timeout:   10 * time.Second,
    Transport: klar.NewTransport(
        klar.WithProvider("anthropic", os.Getenv("ANTHROPIC_API_KEY")),
    ),
}

// Every existing call compiles and runs exactly as before ↓
resp, err := client.Get("https://api.openweathermap.org/data/2.5/weather?q=Colombo")
resp, err := client.Post("https://api.example.com/users", "application/json", body)
resp, err := client.Do(req)
```

### Real example — WeatherService

```go
package weather

import (
    "encoding/json"
    "fmt"
    "net/http"
    "os"
    "time"

    "github.com/thevindu/mcp-gateway/klar"
)

type Service struct {
    client *http.Client  // ← type is still *http.Client
    apiKey string
}

func New(weatherAPIKey string) *Service {
    return &Service{
        // One-field change in the constructor — nothing else in this file moves.
        client: &http.Client{
            Timeout:   10 * time.Second,
            Transport: klar.NewTransport(
                klar.WithProvider("anthropic", os.Getenv("ANTHROPIC_API_KEY")),
            ),
        },
        apiKey: weatherAPIKey,
    }
}

// Current fetches live weather — code identical to the pre-KLAR version.
func (s *Service) Current(city string) (*WeatherResponse, error) {
    url := fmt.Sprintf(
        "https://api.openweathermap.org/data/2.5/weather?q=%s&appid=%s",
        city, s.apiKey,
    )
    resp, err := s.client.Get(url)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    var w WeatherResponse
    return &w, json.NewDecoder(resp.Body).Decode(&w)
}
```

---

## Mode B — Wrap (Go, one-line change)

`klar.Client` is a drop-in replacement for `*http.Client`. Every method has the same signature. The difference from Mode A is the field type changes from `*http.Client` to `*klar.Client`, but all call sites below it are unchanged.

```go
import "github.com/thevindu/mcp-gateway/klar"

// Before
client := &http.Client{}

// After — one line
client := klar.Wrap(&http.Client{},
    klar.WithProvider("anthropic", os.Getenv("ANTHROPIC_API_KEY")),
)

// All of these still compile and work:
client.Get(url)
client.Post(url, "application/json", body)
client.Do(req)
```

Mode B also adds an `Intent` method for natural-language requests:

```go
// No query params — KLAR resolves them from the plain English description
resp, err := client.Intent(ctx,
    "get the weather of colombo",
    "https://api.openweathermap.org/data/2.5/weather",
)
// KLAR forwards: GET .../weather?q=Colombo&units=metric
```

---

## Mode C — Proxy server (any language)

Run KLAR as a standalone server. Point all your API calls to `http://localhost:8080` instead of directly to the external API. Works with any language, any HTTP library, curl, or a browser.

```bash
PROXY_TARGET=https://api.openweathermap.org \
LLM_PROVIDER=anthropic \
ANTHROPIC_API_KEY=sk-ant-... \
go run ./...
```

The full interactive HTML page below demonstrates all three scenarios against the KLAR proxy:

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <title>KLAR demo — weather API</title>
  <style>
    body { font-family: system-ui; max-width: 640px; margin: 3rem auto; padding: 0 1rem; }
    button { margin: .4rem .4rem .4rem 0; padding: .5rem 1.2rem; cursor: pointer; }
    pre { background: #f4f4f4; padding: 1rem; border-radius: 6px; overflow: auto; min-height: 60px; }
    h3 { margin-top: 2rem; }
  </style>
</head>
<body>

<h2>KLAR — live demo</h2>
<p>
  All requests go to <code>http://localhost:8080</code> (KLAR proxy).<br>
  KLAR forwards them to <code>api.openweathermap.org</code>.
</p>

<!-- ── 1. Normal request ───────────────────────────────────────────────── -->
<h3>1 · Normal request</h3>
<p>Well-formed call — KLAR passes it straight through, nothing extra happens.</p>
<button onclick="demo1()">Fetch weather</button>

<!-- ── 2. Self-healing ────────────────────────────────────────────────── -->
<h3>2 · Self-healing (broken field name)</h3>
<p>
  Sends <code>city</code> but the API now expects <code>q</code>.
  KLAR catches the 400, renames the field, retries — the browser gets a 200.
</p>
<button onclick="demo2()">Send broken request</button>

<!-- ── 3. Natural-language intent ─────────────────────────────────────── -->
<h3>3 · Natural-language intent</h3>
<p>
  Sends plain English with no params at all.
  KLAR's Probe resolves it to <code>?q=Colombo&amp;units=metric</code> before forwarding.
</p>
<button onclick="demo3()">Send intent</button>

<pre id="out">— output appears here —</pre>

<script>
const KLAR = 'http://localhost:8080'

function show(label, status, text) {
  document.getElementById('out').textContent =
    `[${label}]  HTTP ${status}\n\n${text}`
}

// 1 — Normal: correct params, passes through untouched
async function demo1() {
  const res = await fetch(
    `${KLAR}/data/2.5/weather?q=Colombo&appid=YOUR_KEY`
  )
  show('normal', res.status, await res.text())
}

// 2 — Self-healing: sends wrong field name "city" instead of "q"
//     KLAR Cortex: ruleRenameMissingField renames it → retries → 200
async function demo2() {
  const res = await fetch(`${KLAR}/data/2.5/weather`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ city: 'Colombo', appid: 'YOUR_KEY' })
  })
  show('self-healed', res.status, await res.text())
}

// 3 — Intent: plain text, no params, X-KLAR-Intent signals the Probe
//     Probe + Analyst: "get the weather of colombo"
//                    → { q: "Colombo", units: "metric" }
//     KLAR forwards: GET /data/2.5/weather?q=Colombo&units=metric
async function demo3() {
  const res = await fetch(`${KLAR}/data/2.5/weather`, {
    headers: { 'X-KLAR-Intent': 'true' },
    body: 'get the weather of colombo'
  })
  show('intent resolved', res.status, await res.text())
}
</script>

</body>
</html>
```

---

## What happens inside KLAR for each scenario

### Scenario 1 — normal pass-through

```
Your app ──GET ?q=Colombo──► KLAR ──► OpenWeatherMap
                                  ◄── 200 { temp: 29 }
         ◄────────────────────────── 200 { temp: 29 }
```

KLAR buffers the body, forwards the request, sees a 2xx, returns it immediately.
The intelligence layer is never invoked.

---

### Scenario 2 — self-healing

```
Your app ──POST { city:"Colombo" }──► KLAR ──► OpenWeatherMap
                                           ◄── 400 "unknown param 'city'"
                               ┌───────────────────────────┐
                               │  Cortex activates         │
                               │  Probe.Learn(errorBody)   │
                               │  → schema: needs "q"      │
                               │                           │
                               │  Rule: ruleRenameMissing  │
                               │  city → q  ✓  (conf 0.85) │
                               └───────────────────────────┘
                          ──POST { q:"Colombo" }──► OpenWeatherMap
                                           ◄── 200 { temp: 29 }
         ◄──────────────────────────────── 200 { temp: 29 }

         [Fix cached → next identical call skips the Cortex entirely]
```

If no rule matches, the **Analyst** (your configured AI provider) receives the full error context and suggests a corrected body. The result is cached in the learning store so every future call with the same shape is instant — the AI is never called twice for the same pattern.

---

### Scenario 3 — natural-language intent

```
Your app ── "get the weather of colombo" ──► KLAR
                                  X-KLAR-Intent: true
                         ┌──────────────────────────────────┐
                         │  Probe detects: not JSON          │
                         │  Analyst.ResolveParams(intent)    │
                         │  → { q:"Colombo", units:"metric" }│
                         └──────────────────────────────────┘
             ──GET /data/2.5/weather?q=Colombo&units=metric──► OpenWeatherMap
                                            ◄── 200 { temp: 29 }
         ◄──────────────────────────────── 200 { temp: 29 }
```

Intent is detected by any of:

| Signal | Example |
|---|---|
| `X-KLAR-Intent: true` header | explicit opt-in |
| `Content-Type: text/plain` | plain text body |
| Body is non-empty and not valid JSON | `"get the weather of colombo"` |

For `GET`/`HEAD`/`DELETE` requests the resolved params go into the **query string**.
For `POST`/`PUT`/`PATCH` they become the **JSON body**.

---

## Decision flow inside KLAR

```
Request received
      │
      ▼
  Intent check ── X-KLAR-Intent / text/plain / non-JSON body?
  (Probe)            Yes → Analyst resolves NL → rewrite request
      │
      ▼
  Forward to external API
      │
      ├── 2xx / 3xx / 5xx ──► return response as-is
      │
      └── 400 / 415 / 422
              │
              ▼
          Probe.Learn(errorBody)   ← updates endpoint schema
              │
              ▼
          Learning store hit? ──yes──► replay cached fix → retry
              │ no
              ▼
          Rules engine
              │ match? ──yes──► apply fix → cache → retry
              │ no
              ▼
          Analyst.SuggestFix()
              │ suggestion? ──yes──► cache → retry
              │ no
              ▼
          Return original error to caller
```

---

## Intelligence toggle

Disable the entire Cortex to run KLAR as a plain proxy — useful for
side-by-side demos, unit tests, or tracing unexpected rewrites.

```bash
# Proxy mode
INTELLIGENCE_ENABLED=false go run ./...
```

```go
// SDK mode
client := &http.Client{
    Transport: klar.NewTransport(klar.WithIntelligence(false)),
}
// or
client := klar.Wrap(&http.Client{}, klar.WithIntelligence(false))
```

---

## Provider reference

| Provider | `WithProvider` / `LLM_PROVIDER` | Key env var | Default model |
|---|---|---|---|
| Claude (Anthropic) | `"anthropic"` | `ANTHROPIC_API_KEY` | `claude-haiku-4-5-20251001` |
| GPT (OpenAI) | `"openai"` | `OPENAI_API_KEY` | `gpt-4o-mini` |
| Gemini (Google) | `"gemini"` | `GEMINI_API_KEY` | `gemini-2.0-flash` |
| No-op | `"noop"` | — | rules-only, no AI calls |

Rules always run before the Analyst. The Analyst is only called when no rule matches.
Once a fix is cached, neither rules nor the Analyst are called again for that pattern.

---

## API reference (klar package)

```go
// Transport — Option A
klar.NewTransport(opts ...Option) *Transport     // http.RoundTripper

// Client — Option B
klar.New(opts ...Option) *Client                 // fresh http.Client underneath
klar.Wrap(base *http.Client, opts ...Option) *Client

// Client methods (identical signatures to *http.Client)
(c *Client) Do(req *http.Request) (*http.Response, error)
(c *Client) Get(url string) (*http.Response, error)
(c *Client) Post(url, ct string, body io.Reader) (*http.Response, error)
(c *Client) PostForm(url string, data url.Values) (*http.Response, error)
(c *Client) Head(url string) (*http.Response, error)

// Intent — KLAR-only
(c *Client) Intent(ctx context.Context, intent, targetURL string) (*http.Response, error)

// Options
klar.WithProvider(provider, apiKey string) Option
klar.WithModel(model string) Option
klar.WithIntelligence(enabled bool) Option
klar.WithTimeout(d time.Duration) Option
```
