<p align="center"><img src="web/static/icon.svg" width="72" alt="Dogear logo"></p>
<h1 align="center">Dogear: Bee AI alternative in Go</h1>
<p align="center">A self-hosted day journal that writes a short page for each day from what you give it, and finds it again when you ask.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![A day page with a summary, entries by time and suggestions in the margin](docs/screenshots/day.jpg)

## What it does

Dogear is built around the day and what the days add up to. You give it lines, pictures or a calendar file. It does not record in the background and does not work with Bee hardware.

- **Quick entries**: type, dictate in the browser, add a picture with a caption, name a place. Add something to an earlier day at any time
- **A page for each day**: entries by time and a short summary. Each sentence links to the entries it comes from
- **Your corrections stay**: a summary that you changed is not written over unless you ask for a new one, and one that you took away does not return
- **Suggestions, not claims**: facts about you, names and to-dos found in entries wait for your yes. A refused one does not come back
- **People and places**: who came up, on which days and when last
- **Ask your journal**: "When did I last see Mila?", "What happened last week?". Answers link to the days. If there is nothing, it says "Nothing written about that"
- **Weeks, months, years**: reviews, words that came up more than usual, this day in earlier years, and a year book to print
- **Gentle habits**: dots for the last 28 days, no streaks. Mood is off until you switch it on
- **Devices and files**: private addresses for your phone shortcuts and scripts, calendar import, export as Markdown, JSON and pictures, and import back

## Privacy

| Who | What they can see |
| --- | --- |
| You | Everything |
| Colleagues, workspace owners, administrators | Nothing in the app, except entries of a day that you share |
| A shared day | Only the entries you ticked, with a colleague or by link, until the date you set. Never mood, facts, people or to-dos |
| Whoever runs the server | **Can technically read the database and its backups.** Entries are not encrypted with a key that only you hold |
| A language model | Nothing, until you agree to that exact model and address. A changed connection needs a new agreement |
| The maker of your browser | Some browsers send the sound to their maker while you dictate. The app says so before the first use |

- The journal locks after a time without activity and asks for your password.
- Pictures are checked by content and drawn again, so location and camera data are gone.
- Deleting an entry, a day, a person or the whole journal also removes search words, pictures, suggestions, summary sentences and shares. Deleted text is overwritten in the database files. Backups are not reached.
- When an entry suggests danger, the page shows contacts for local help. Nobody is told. Dogear does not diagnose and gives no health advice. The check knows a list of English phrases and will miss others.

## With and without a language model

| | Without a model | With a model |
| --- | --- | --- |
| Summary | Sentences picked from your own entries | New sentences; one without a source entry is thrown away |
| Facts, names, to-dos | English phrases, by rules | Also facts and to-dos the model finds, as suggestions |
| Questions | Finds entries by word, person, place and time | Also a written answer from the entries found |
| Search, reviews, year book, export | Yes | Yes |

## Screenshots

| Ask your journal | A year at a glance |
| --- | --- |
| ![Entries that answer a question](docs/screenshots/ask.jpg) | ![Twelve months with written days marked](docs/screenshots/days.jpg) |

| A month in review | A day in another time zone |
| --- | --- |
| ![Days, people, places and words of a month](docs/screenshots/month.jpg) | ![Entries keep the clock of the place they were written in](docs/screenshots/travel.jpg) |

| Privacy | Administration |
| --- | --- |
| ![Who can see what, lock and language model](docs/screenshots/privacy.jpg) | ![Platform administration](docs/screenshots/admin.jpg) |

| Public site | Mobile |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | <img src="docs/screenshots/mobile.jpg" width="260" alt="A day on a phone"> |

## Send a line from your own device

Make an address under **Devices**, then:

```bash
curl -X POST http://127.0.0.1:8080/in/YOUR_ADDRESS \
  -H "Authorization: Bearer YOUR_SECRET" \
  -H "Content-Type: application/json" \
  -d '{"text": "Heron on the jetty", "place": "Harbour", "id": "heron-1"}'
```

A repeated `id` counts once. An address can also be set to take only requests signed with HMAC-SHA256. The API documentation in the app shows how.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Journal export and import; search and CSV export for questions and help contacts |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Everyone | Their own journal, which no other role can open |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, local help contacts |
| Editor | Change the daily questions of the workspace |
| Viewer | Read the daily questions and help contacts |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation, but no journal |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/bee-ai-alternative-source-code.git
cd bee-ai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Any server with an OpenAI-compatible chat API works, for example Ollama, LM Studio, vLLM or a hosted provider. A manager connects it, and each person decides under **Privacy** whether their own journal may use it.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- Suggestions, danger phrases and time words in questions are recognised in English. Entries and search work in any language.
- Journals are not end-to-end encrypted.
- Dictation needs a browser with speech recognition, such as Chrome, Edge or Safari. It was tested with a simulated recogniser, not with a real microphone.
- The language model connection was tested with a simulated server.
- One import can hold up to 160 MB and 50,000 entries.
- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

This is an independent project. It is not connected to, endorsed by or made from the code of Bee or its owners. "Bee" is a trademark of its owner and is used here only to describe the kind of product.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
