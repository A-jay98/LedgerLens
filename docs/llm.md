# LLM categorising

A language model suggests a category for a **merchant the household has never been asked about**. That is the only thing it does; insights are computed without it. It is off until a key exists: no key means nothing runs and nothing errors, and new merchants wait in Review.

## What may leave the server

One request body is built, in `internal/llm/request.go` (`BuildSuggestRequest`), from two inputs only:

- merchant display names with every digit replaced by `#`, words containing `@` dropped, at most 60 characters;
- the household's category names, as `Parent > Child` paths.

A merchant a person has named (Household → Places, or the name field when editing a transaction) is never sent, and is not asked about later. Naming two merchants the same merges them; descriptors of the merged merchant keep landing on it in later imports.

Never sent: amounts, dates, account names or numbers, person names, ids, descriptors, or anything about incoming money, transfers, card payments or e-transfers. Only merchants that have *outgoing spending without a category* are candidates, and merchants whose key looks like a person-to-person payment (`INTERAC`, `E-TRANSFER`, `ZELLE`, …, see `personToPersonPattern`) are never asked about at all.

The person-to-person filter is a best-effort deny-list on the merchant key and each descriptor; a payment to a person worded unlike any listed keyword would be sent as a merchant name (digits masked). The daily cap is checked before each request without a lock, so parallel households may overshoot by a request or two.

`TestRequestBodyHoldsOnlyWhatMayBeSent` captures the exact bytes a fake provider receives and asserts the field list and that none of a set of planted secrets (amounts, dates, store numbers, account and person names, ids, the API key itself) appears anywhere. A change that widens what is sent must change that test on purpose.

Merchant names are untrusted text. The prompt says so, and the answer is treated as data too: JSON of the asked shape, ids only from the batch, category only from the offered list, confidence 0..1. Items that fail are dropped; a reply with no valid item counts as a failed call and the next provider is tried.

## Filing without asking

A suggestion is used without asking (`categorise.auto_accept`, on by default; an admin who set it off keeps that) only when all of these hold:

- the model's confidence is at least `categorise.auto_accept_at` (90) and `categorise.confident_at` (80). A model's own confidence runs high, so this is a floor, not proof;
- the charge is spending or a fee, and no larger than `categorise.auto_accept_max_cents` (30000; 0 = no limit). Big or unusual charges are always asked about;
- no rule, statement category or person's choice applies (those come first).

Everything else waits in Review as before. Changing any of these settings re-runs categorisation for every household, as does starting the server, so charges already waiting in Review benefit too.

What was filed this way is Review → **Filed for you** (`GET /transactions?auto=true`: source `llm`, no Review reason, not yet touched by a person). **Keep** confirms it (and remembers the merchant); opening a charge and picking another category remembers the merchant by default and fixes its past charges. Either way the charge leaves the list.

Home counts such spending as in focus (confident and one tap from undone) but states the amount on its own line so it is not mistaken for something a person confirmed; the monthly story's certainty check (90 %) uses the same figure. Home's quick questions follow Home's month and person.

If requests fail, Admin → LLM shows a red banner (latest request failed and none has worked since) with the provider's error; rules keep categorising and new merchants wait in Review.

## Providers

Plain `net/http` against OpenAI-compatible `chat/completions` with `response_format: json_schema` (strict). Tried in order, falling through on any failure. A 400 to the strict-schema request is retried once in plain JSON mode (the answer is validated as data either way) (429, 5xx, timeout, network, invalid output):

| Provider | Base URL | Default model | Source |
|---|---|---|---|
| Gemini | `https://generativelanguage.googleapis.com/v1beta/openai/` | `gemini-3.5-flash-lite` | ai.google.dev/gemini-api/docs/models (checked 2026-12-25) |
| Groq | `https://api.groq.com/openai/v1` | `openai/gpt-oss-20b` | console.groq.com/docs/structured-outputs (strict schema output; not on the deprecation list at console.groq.com/docs/deprecations) |
| Custom | `llm.custom_base_url` | `llm.custom_model` | any compatible server, e.g. Ollama |

Models are settings; change them when a provider retires one. Keys are secret settings (`llm.gemini_api_key`, `llm.groq_api_key`, `llm.custom_api_key`), write-only in Admin → LLM.

Other settings: `llm.enabled`, `llm.max_calls_per_day` (50, UTC day, every request counts including failures), `llm.batch_size` (25; Groq's free tier allows about 8K tokens a minute), a 6 s pause between requests of one run, `retention.llm_call_days` (180).

## Flow

The after-import pipeline ends with an `llm` step that enqueues `llm.suggest{household_id}` (unique per household while pending) when a provider is configured. The job asks in batches until no merchant is waiting, the day's cap is spent or all providers fail, stores the answer on `merchant.suggested_*` (`suggested_at` is set even when the model gave no usable category, so a merchant is asked once), then runs the `categorise` step so suggestions reach transactions. Provider failures are not job errors (no retry storm); they are in `llm_call` and Admin → LLM, and the next import or **Run now** tries again.

Every request is a row in `llm_call` (provider, model, purpose, counts, tokens, duration, an error such as `http_429` or `http_400: <the provider's own message, cleaned, max 240 chars, key removed>`), never the request or reply text.

## Admin → LLM

Providers and whether they are configured, requests today and this month, merchants waiting, **Test** (a made-up request of realistic size, 64 categories and 5 merchants, to each configured provider), **Run now**, recent errors.

## Free-tier limits (read 2026-12-25)

- Groq (console.groq.com/docs/rate-limits): `openai/gpt-oss-20b` and `-120b`, `qwen/qwen3.8-27b`: 10 requests/min, 100/day, 8K tokens/min, 200K tokens/day. The page labels the table as developer-plan base limits.
- Gemini: Google no longer lists numbers in the docs (ai.google.dev/gemini-api/docs/rate-limits points to AI Studio). A third-party reading of AI Studio from 2026-10-21 (imisofts.com/blog/gemini-api-free-tier-limits) gives `gemini-3.5-flash-lite` 15/min, 500/day, 250K tokens/min; `gemini-3.8-flash` 5/min, 20/day; `gemini-2.5-flash-lite` 10/min, 20/day. Check your own project in AI Studio.
- Saved settings naming a retired model (Groq llama-3.1/3.3, qwen3-32b, qwen3.6, llama-4-scout; Gemini 2.0, 2.5-flash-lite) fall back to the provider default at run time.

## Not proven without a key

Only fake servers were used. Not verified against the real services: that Gemini's OpenAI-compatible endpoint accepts the strict schema (`additionalProperties: false`, an `enum` of paths) as sent, and the free-tier limits of the default models. **Admin → LLM → Test** shows this on the first real key.

## Call log (debugging)

Admin → LLM lists the most recent requests and opens the exact request and response body of each, including failed and timed-out calls. It is kept in memory only (bounded ring, lost on restart), admin-only, and controlled by the `llm.capture_calls`, `llm.capture_max_calls` and `llm.capture_max_body_kb` settings. The bodies contain merchant names from the household's transactions. The API key travels in the `Authorization` header, which is never recorded, and an exact copy of it echoed back in a body or error (also JSON- or URL-escaped) is replaced with `[redacted]`. A provider that echoes only a masked fragment of the key is not caught. URLs are stored without credentials or query. The persistent `llm_call` table is unchanged and still holds no text.
