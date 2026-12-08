# Card Wars Arena

Card Wars Arena is a web port of the Adventure Time Card Wars card game. Play the computer, or a friend with a room code, in your browser.

- Play against a bot, or against a friend by sharing a room code
- Nine ready-to-play starter decks, each with its Hero
- Optional sign-in with Discord or GitHub, to build and keep your own decks in a deck builder, and copy decks to and from plain text (Card Dweeb lists too)
- A Go rules engine that runs the real rules, and a browser client with animations and no build step

> **This is an unofficial fan project.** See [A fan project](#a-fan-project) below.

```
server/   Go rules engine, card data, game server and terminal client (see server/README.md)
web/      the browser client: plain ES modules, no build step (see web/README.md)
```

The two halves talk over the WebSocket protocol in [`server/docs/protocol.md`](server/docs/protocol.md);
a change to it changes both, which is why they live in one repository.

## Quick start

You need [Docker](https://docs.docker.com/get-docker/) with Compose.

```bash
docker compose up -d --build
```

Then open http://localhost:8088, pick a deck and press **Practice**. To play a friend, choose **Make a new room**
and send them the code. How to play is in [`web/README.md`](web/README.md#how-to-play).

## Running your own server

The images are published for each release to GitHub's container registry as
`ghcr.io/lukas-simonson/cardwarsarena-server` and `ghcr.io/lukas-simonson/cardwarsarena-web`
(`linux/amd64` and `linux/arm64`). `docker-compose.yml` uses them: pin a version, or keep `latest` and update with

```bash
docker compose pull && docker compose up -d
```

> **Renamed.** Up to v0.4.0 the images were published as `ghcr.io/lukas-simonson/cardwarstcg-server` and `-web`.
> They are not updated any more: switch to the `cardwarsarena-*` names above from the first release after the rename.

The first time, the packages may be private: make them public under the repository's Packages settings, or
`docker login ghcr.io` with a token that has `read:packages`. Merging to `main` publishes nothing;
see [CONTRIBUTING.md](CONTRIBUTING.md#releases).

### Configuration

Both images are configured through environment variables, so they run on any host that runs containers
(compose, Railway, Fly, a VPS). The server's settings are also command-line flags; the flag wins when both are set.

**Server** (`cardwarsarena-server`, listens on 8080):

| Variable | Flag | What it does |
|---|---|---|
| `CARDWARS_DB` | `-db` | The SQLite file for accounts and decks. Without it nothing is kept. In the image, put it on a volume, e.g. `/var/lib/cardwars/cardwars.db`. The compose file does this. |
| `CARDWARS_AUTH` | `-auth` | `none` (the default) or `oauth` for sign-in with Discord and GitHub. `oauth` needs `CARDWARS_DB` and `CARDWARS_PUBLIC_URL`. |
| `CARDWARS_PUBLIC_URL` | `-public-url` | Where browsers reach the site, e.g. `https://cards.example.com`: the address only, with no path. Providers send people back to it, and it decides whether cookies are `Secure`. |
| `CARDWARS_DISCORD_CLIENT_ID`, `CARDWARS_DISCORD_CLIENT_SECRET` | | The app's credentials at Discord. A provider without both is not offered. |
| `CARDWARS_GITHUB_CLIENT_ID`, `CARDWARS_GITHUB_CLIENT_SECRET` | | The same for GitHub. |
| `CARDWARS_FEEDBACK` | `-feedback` | `1` shows links to this project's bug, card-problem and feature forms and its GitHub repository under the home screen. Off by default, so a server of your own does not send reports to this project. |
| `CARDWARS_SANDBOX` | `-sandbox` | On by default; `0` turns off sandbox rooms (games that start from a scenario, for testing; see [Sandbox](server/docs/protocol.md#sandbox)). |
| `CARDWARS_STATS` | `-stats` | On by default; `0` turns off the shared totals behind `GET /api/stats`. See [Statistics](#statistics). |

The other flags (`-addr`, `-data`, `-origins`, `-bot-delay`, `-dev`) are described in [`server/docs/protocol.md`](server/docs/protocol.md).

### Statistics

The server counts a few shared totals for the whole site, served by `GET /api/stats` (its shape is in [`server/docs/protocol.md`](server/docs/protocol.md#statistics)): games started,
completed and abandoned (and against the bot or a person), who won against the bot, cards played by type (and how often each
card), Floops, Fights, damage dealt, Creatures destroyed, Hero abilities used, and games started and won per starter deck.
They are counted from the game engine's own events, so a player cannot change them. They are also kept **per day** (UTC), so `GET /api/stats?from=2026-12-01&to=2026-12-07&daily=1` gives a week and its trend; the all-time totals stay as they are (see [By day](server/docs/protocol.md#by-day)).

The totals can be read as a page at **`/stats`** on the web client (tiles and bars, refreshed every 30 seconds). It shows a chosen **range of days** (today, the last 7 or 30 days, all time, or any two dates, in UTC), a **trend** by day for games, cards, Floops, Fights or damage, and can **compare** the range with the previous period or with other dates, with the change beside each figure. What is being looked at is kept in the address, so a link shows the same view. It is not linked from the game and is marked `noindex`; it is not a secret, since `GET /api/stats` is public, so it only keeps the page out of the way. Its code is in `web/stats/`, and `node serve.mjs` in `web/` serves it for development (it needs `/api` on the same origin, as the Caddy image provides).

What is **not** recorded: anything about a person. A counter is a name and a number. Nothing is tied to an account, a name,
an address, a cookie or a room, signed-in players and guests count the same, no game is stored, and a deck a player built
counts only as one "custom" bucket, never by its cards or owner. Games on a development server (`-dev`) are not counted.

A game is *completed* when it reaches a winner. A player leaving, or the room timing out, before that makes it *abandoned*;
a room still waiting for a second player is not a game, and a reconnect is not a new game.

With `CARDWARS_DB` the totals are kept (written every few seconds and on shutdown, adding to what is stored); without it
they live in memory and start again at zero on restart. `-stats=false` (or `CARDWARS_STATS=0`) turns it all off.

**Web** (`cardwarsarena-web`, Caddy, listens on 80):

| Variable | What it does |
|---|---|
| `CARDWARS_UPSTREAM` | Where the game server is, as `host:port`. Defaults to `server:8080`, the name compose gives it. |

### Signing in

By default the server is anonymous and everyone plays as a guest. To let people sign in:

1. Register an app with Discord and/or GitHub, with the callback `<public url>/api/auth/callback/discord` (or `/github`).
2. Copy `.env.example` to `.env` and fill in the address and the credentials.
3. `docker compose up -d`.

Only the provider's id for the person, a display name and a picture address are stored: no email and no password.
Signed-in players play under their account name and can build, save and play their own decks. Guests can still play.

### Things to know

- The browser must reach the web image and the server through **one address**: the web image serves the page and
  proxies `/ws` and `/api/*` to the server, and sign-in relies on the cookie being first-party. Expose the web image
  publicly and keep the server private.
- The server runs as a non-root user (uid 65532), so the directory behind `CARDWARS_DB` must be writable by it. A named
  volume is; a folder on the host needs `chown 65532:65532`. The card data lives in the image at `/data`: do not mount over it.
- Games live in the server's memory, so restarting it ends every game in progress. Accounts and decks are in the database
  and survive.
- A database file can be used by one server at a time: run a single instance.
- To publish the compose setup, point your own reverse proxy at port 8088 of the `web` container and keep the `Host`
  header (Caddy's `reverse_proxy` does by default), which the WebSocket origin check compares.

## Development

You need Go (the version in [`server/go.mod`](server/go.mod)) and Node 22 or newer. Run the server and the client
in two terminals:

```bash
cd server && go run ./cmd/cardwarsd -origins 'localhost:*'   # the game server on :8080
cd web && npm start                                          # the client on :5173
```

Then open http://localhost:5173/. Run the tests with:

```bash
cd server && go test ./...
cd web && npm test
```

Each directory's README has the details: [`server/README.md`](server/README.md) covers the engine, the card data and
the terminal client, and [`web/README.md`](web/README.md) covers the client's layout and tests. How we work, and how
to add or fix a card, is in [CONTRIBUTING.md](CONTRIBUTING.md).

## Contributing

Bug reports, card fixes and pull requests are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first. Planned work
is tracked in the [issues](https://github.com/Lukas-Simonson/CardWarsArena/issues).

## A fan project

Card Wars Arena is an unofficial, non-commercial fan project. It is not affiliated with, authorized by or endorsed by
Cartoon Network, Warner Bros. Discovery, Cryptozoic Entertainment or anyone else who owns rights to Adventure Time or
Card Wars.

Adventure Time, Card Wars, and their characters, names, card text, artwork and other related material are the
property of their respective owners, and no ownership of them is claimed here. This repository's license covers the
code written for this project, not that material. If you are a rights holder and want something changed or removed,
please [open an issue](https://github.com/Lukas-Simonson/CardWarsArena/issues) and it will be dealt with promptly.

## AI Disclosure

AI coding assistants were used to build this project. Much of the code, tests and documentation was written
with their help, directed and reviewed by the project's maintainers and contributors, who decide what is built
and what is merged. Commits and pull requests made with AI assistance say so in their attribution lines.

The game's rules, the card catalogue and the card images come from the Adventure Time Card Wars card game and
were not generated by AI. The code is tested (see [Development](#development)), but it may still have bugs,
including rules mistakes. If a card does the wrong thing, please
[open an issue](https://github.com/Lukas-Simonson/CardWarsArena/issues).

Contributions made with AI assistance are welcome; please say so in the pull request.

## License

The code is released under the [MIT License](LICENSE). It applies to the source code only, as described above.
