# Client protocol (version 1)

This is what a client (the web client, the debug page, a bot) speaks to
`cardwarsd`. The server owns every rule; a client only renders the view it is
sent and asks for actions the view says are legal.

## Transport

- WebSocket at `/ws`; every message is one JSON **text** frame (max 16 KiB).
- Browsers must connect from the server's own origin, or from one listed in
  `-origins` (e.g. `localhost:*`). The same list controls which origins may read
  the JSON API (CORS). Non-browser clients send no `Origin` and are always allowed.
- Each connection is rate limited (default burst 40, 20 messages/s). A
  `rate_limited` error means the message was dropped: resend it. A client that
  keeps flooding (25 refused messages in a row) is disconnected.
- **A `rate_limited` message is dropped and nothing else happens**, so no
  update follows: wait a moment and send it again. Likewise a `stale_state` error
  means the next update is on its way; choose again from that one.
- The server pings every 30 s; use any WebSocket library's default pong.

Plain HTTP endpoints:

| path | |
|---|---|
| `GET /api/bots` | `{"default":"heuristic","bots":["heuristic","random"]}`: the bots `create` may ask for |
| `GET /api/stats` | shared totals for the whole site, nothing per player: see [Statistics](#statistics). Public, read-only, cached for 5 s. `404` (`stats_off`) when the server runs with `-stats=false` |
| `GET /api/feedback` | `{"enabled":true,"links":[{"id":"bug","label":"Report a bug","url":"https://…"}]}`: the links the home screen shows. `enabled` is false, and `links` empty, unless the server runs with `-feedback` |
| `GET /api/decks` | decks: `set`, `name`, `owner`, `size`, `cards` (ids, one per copy), `landscapes`, `hero` (card id), `playable`. `?lang=<tag>` adds `title`, `owner_title` and `set_title` in that language where the card data has them; `name` and `set` stay English and are the deck's identity |
| `GET /api/cards` | every card: printed fields (`id`, `name`, `type`, `landscape`, `cost`, `attack`, `defense`, `text`, `image_url`) and `modeled`. `?lang=<tag>` gives `name`, `text`, `notes`, `clarification` and `image_url` in that language where the card data has them (`fr-CA` falls back to `fr`, then English), with `name_en` when the name differs. The answer has `Content-Language`. See [localization.md](localization.md) |
| `GET /api/auth/config` | `{"mode":"none"\|"oauth","providers":[{"name":"github","label":"GitHub"}]}`: what the client may offer |
| `GET /api/auth/me` | `{"user":{"id","name","avatar"}}`, or `{"user":null}` when not signed in |
| `GET /api/auth/login/{provider}` | start signing in: redirects to the provider (`-auth oauth` only). `?return=<page>` is where to come back to: this site, or a host allowed by `-origins` |
| `GET /api/auth/callback/{provider}` | where the provider sends people back; sets the session cookie and redirects to `/` (or to `/?login_error=denied\|state\|failed`) |
| `POST /api/auth/logout` | ends the session and clears the cookie |
| `GET /api/my/decks` | the signed-in player's saved decks (needs `-db`; 401 when not signed in) |
| `POST /api/my/decks` | save a deck: `{"name","hero","cards":[ids, one per copy]}` as `application/json`; 201 with the deck |
| `PUT /api/my/decks/{id}` | replace one of your decks; 404 if it is not yours |
| `DELETE /api/my/decks/{id}` | delete one of your decks; 204 |
| `GET /api/my/deck-prefs` | what the home screen's deck shelf remembers for you (see Deck shelf settings below); 401 when not signed in |
| `PUT /api/my/deck-prefs` | replace them; 200 with what was kept |
| `GET /healthz` | `ok` |
| `GET /` | the debug client |

Card data never changes during a game, so fetch `/api/cards` once and look cards
up by `id`. Views refer to cards only by `id` and instance `uid`.

## Lifecycle

```
connect                      ← hello
create {deck, vs_bot}        ← joined, then (vs bot) update…   or (PvP) waiting
join {room, deck}            ← joined, update…                 (host also gets opponent)
action {action, seq}         ← update to every seat            or error to you
leave                        → the room closes for both        ← room_closed to the other seat
(connection drops)           → seat stays reserved; opponent gets opponent{connected:false}
rejoin {room, token}         ← joined, update (current state)
```

`create` seats you in seat 0; the player who joins is seat 1. The server picks
who goes first. Keep the `token` from `joined` (the debug page keeps it in
`sessionStorage`): it is the only way to get your seat back.

## Client → server

```jsonc
{"type":"create","name":"Lukas","deck":"finn","vs_bot":true,"bot_deck":"jake"}
{"type":"join","room":"B69K","name":"Ann","deck":"jake"}
{"type":"rejoin","room":"B69K","token":"0f59…"}
{"type":"action","seq":12,"action":{"kind":"play_card","card":57,"lane":2}}
{"type":"leave"}
{"type":"ping"}
```

- `deck` is words matched against `"SET Deck name"` (`"finn"`, or `"Finn Vs Jake Finn"`); words that name one deck on its own win over the set's name. The match must
  be unique and playable. `bot_deck` defaults to the next playable deck. `bot` (with `vs_bot`) names the bot
  from `/api/bots`; the default is `heuristic`, and an unknown name is a `bad_request`.
- A signed-in player may ask for one of their saved decks as `"my:<id>"` (from `GET /api/my/decks`) in `deck`;
  it must be playable (`unknown_deck` if it is not theirs or the player is a guest, `deck_not_playable` with the
  reasons if it is unfinished). `bot_deck` takes the same: a starter deck, or `"my:<id>"` for one of the player's own (the same errors apply).
- **Signed-in players** (`-auth oauth`; the session cookie is sent with the WebSocket upgrade) play under
  their account name: `name` is ignored. Guests choose their own. Who a connection is is fixed when it opens,
  so reconnect after signing in or out.
- `seed` (create only) is honoured only when the server runs with `-dev`.
- **Always send `seq`** with an action: the `seq` of the update you chose it from.
  If anything has happened since (the bot moved, the opponent acted) the server
  replies `stale_state` and changes nothing; wait for the next update and choose
  again. Without `seq` the action is applied to whatever the position is now.

## Server → client

| `type` | fields |
|---|---|
| `hello` | `protocol` |
| `joined` | `room`, `seat` (0/1), `token`, `vs_bot`, `names`, `avatars` |
| `waiting` | `room`: share this code |
| `update` | `seq`, `view`, `events`, `names`, `avatars` |
| `opponent` | `connected`, `name` |
| `room_closed` | `reason` (`host_left`, `opponent_left`, `room_expired`), `message` (the same in English) |
| `error` | `code`, `reason`, `params`, `message` |
| `pong` | |

`avatars` is in the same order as `names` (seat 0, seat 1): the address of each player's picture at their sign-in
provider (Discord or GitHub), or `""` for a guest or the bot. A client shows the picture, and falls back to the
name's first letter when it is empty or does not load. The addresses are on the providers' own image hosts, so the
viewer's browser loads them from there.

`update.seq` increases by exactly 1 for every change to the game. `events` is
what just happened, as *this seat* may see it (animate these); `view` is the full
resulting position (render this). After a `rejoin` you get one `update` with the
current `seq` and no events.

### Error codes

The server sends no prose a player has to read: it sends what went wrong as codes and values, and the client words it
in the player's language. An `error` has

- `code`: the kind: `bad_request`, `unknown_deck`, `deck_not_playable`, `room_not_found`, `room_full`, `not_in_room`,
  `already_in_room`, `bad_token`, `illegal_action`, `game_not_started`, `server_full`, `rate_limited`, `stale_state`,
  `wrong_room_kind`, `sandbox_off`, `bad_scenario`, `bad_log` (see "Sandbox").
- `reason` (when there is one): exactly what. For `illegal_action` it is the rule that was broken: `game_over`,
  `wrong_phase`, `not_your_turn`, `already_decided`, `no_mulligan`, `unknown_action`, `no_such_card`, `bad_lane`,
  `no_actions`, `landscapes`, `flooped`, `deck_empty`, `no_attacker`, `first_turn`, `not_playable`, `cannot_attack`,
  `no_target`, `not_ready`, `no_ability`, `pending`, `no_pending`, `bad_target`, `condition`, `choice`, `no_choice`,
  `limit`, `option_required`, `edit_not_now`, `edit_bad`, `bad_at`, `snapshot_not_now`, `no_floop`, `frozen`, `not_frozen`, `no_replace`, `inert`. For `bad_request` it is `not_text`,
  `invalid_json` (`detail`), `action_required`, `unknown_message_type` (`type`), `unknown_bot` (`name`, `bots`). For
  `unknown_deck` it is `no_deck_matches` (`query`), `deck_ambiguous` (`query`, `decks`), `deck_not_found`,
  `sign_in_required` or `no_bot_deck`; for `deck_not_playable`, `problems` lists the deck's problems (see below).
- `params`: the values a message about it needs. A card is named by its id (`card`), never by its name, so a client
  can use the name in its own language. `stale_state` has `seq` (where the game is now).
- `message`: the same in English, for logs and for a client that does not know the code. It may change; do not match on it.

The deck API (`/api/my/decks`) answers a failure with `{"error": "<English>", "code": "...", "params": {...}}`: `sign_in_required`
(401), `wrong_origin` (403), `json_required` (415), `not_a_deck` (400, `detail`), `unknown_card`, `not_a_hero`,
`hero_as_card` (`card`), `too_many_copies` (`card`, `max`), `deck_too_large` (`max`), `landscape_count` (`lanes`),
`not_a_landscape` (`landscape`) (all 422), `deck_limit` (409, `max`), `deck_not_found` (404) and `store_unreachable` (500).

A *problem* is `{"code", "params", "text"}`: the same three things in one object. The deck problems below are a list of
them: `choose_hero`, `deck_too_small` (`n`, `min`), `choose_landscapes_rainbow`, `too_many_landscape_types` (`types`,
`lanes`) and `unmodelled` (`card`).

## The view

```jsonc
{
  "you": 0, "phase": "main", "turn": 4, "active": 0, "first": 1,
  "actions_left": 2, "spells_this_turn": 0,
  "over": false, "winner": 1,            // winner only when over
  "preload": ["cool-dog", "the-pig"],   // card ids whose art to fetch early (see "Hidden information")
  "awaiting": [0],                       // seats that must decide now (both, during mulligan)
  "pending": {"uid":9,"card":"cool-dog","owner":1},  // Silo of Truth: must be played first
  "question": {"player":1,"card":"abraca-amadeus","text":{"key":"question.discard","params":{"n":2}},"answer":"hand","options":[…]},  // see "Questions"
  "legal": [ …actions… ],                // only when you are in `awaiting`
  "players": [ { …seat 0… }, { …seat 1… } ]
}
```

A player:

```jsonc
{ "hp": 25, "burn": 0, "deck_count": 35, "hand_count": 5,
  "hero": {"uid":2,"card":"finn","owner":0},         // the deck's Hero, public; its abilities are in `legal`
  "hand": [{"uid":3,"card":"the-pig","owner":0}],   // ONLY your own seat
  "discard": [ … ],                                  // public, both seats
  "kept": true, "mulliganed": false,
  "lanes": [ { "landscape":"blue_plains", "face_down":false, "frozen":false,
               "creature": { "uid":7,"card":"cool-dog","owner":0,
                             "damage":2,"status":"ready",   // ready | flooped | fought
                             "attack":2,"defense":7,         // current values, modifiers included
                             "protected":false,"stolen":false,"silenced":false,"lent":"","changed_lanes":false,
                             "types":["rainbow"],            // only when its Landscape types are not its card's own
                             "under":[ {"uid":12,"card":"fancy-zebracorn","owner":0} ] },  // only with cards under it (Carmel Camel)
                             "tokens":{"attack":2,"burn":1}, "gobbled":[ {"uid":14,"card":"adored-cobnoblin","owner":0} ] },  // tokens on it by kind ("attack", "burn"), and the Gobble Creatures it replaced
               "building": { "uid":8,"card":"blood-fortress","owner":0,"status":"ready" },
               "extra": [ { "uid":9,"card":"farmhouse","owner":0,"status":"ready" } ] } ] }  // 4 lanes; extra only with Burly Lumberjack
```

`rainbow_hand` (your seat only) lists the uids in `hand` that are Rainbow cards until the end of the turn (Woadic Weirdo).

Lane index 0–3 is the same Lane on both sides: `players[0].lanes[2]` faces
`players[1].lanes[2]`. **Hidden information is absent, not hidden**: the
opponent has `hand_count` but no `hand`, and neither deck's contents are sent.
Opponent draws arrive as events with `card: 0`.

### Hidden information: `preload`

The one place hidden cards are named is `preload`, a list of card ids that lets the client
fetch their art before it is needed: the opponent's hand and your next 3 draws, together, with
repeats removed and sorted, so nothing says which card is which or in what order. Whoever reads
the traffic still learns that those cards are somewhere in the opponent's hand or on top of
their own deck. This is a deliberate trade for faster-loading art, not an oversight. Without
it nothing would be known until a card is played or drawn. Drop the field to remove the leak.

## Actions

An action is `{ "kind": …, "card"?, "lane"?, "source"?, "index"?, "cost_targets"?, "targets"? }`.
**Send back exactly an object from `view.legal`.** Do not construct actions.

| `kind` | when | fields |
|---|---|---|
| `keep_hand`, `mulligan` | mulligan phase | |
| `play_card` | main | `card` (hand uid), `lane` (not for Spells), `cost_targets`, `targets`. A legal one also carries `piles` (the seats whose discard piles it may take a card from, when either player's will do) and `labels`, `skip_labels` and `groups`, one per target slot, for display (what each choice is for, what leaving an optional slot empty does, and which slots share one target, as heal-or-damage does); they are ignored when played |
| `draw` | main | spend 1 Action to draw |
| `floop` | main | `lane`, `source` (`creature`/`building`), `index` (which of the card's Floop abilities, default 0: its own come first, then one its Hero grants it, as with Finn), `targets`. A legal `floop` also carries `via: "hero"` when the ability is granted (display only) |
| `activate` | main | `lane`, `source`, `index`, `targets`; `source: "hero"` for a Hero's ability (no `lane`). A legal one carries `offer: true` when it is an offer ("you may" at the start of the turn: Ms. Mummy, Mossglen Retreat), which lapses as soon as the player does anything else (display only) |
| `end_main` | main | go to the Fight phase (ends the turn on the first turn or with no one able to Fight) |
| `attack` | fight | `lane` |
| `play_pending` | after Silo of Truth | `lane`, `targets` |
| `thaw` | main | `lane` (one of your frozen Landscapes), `card` (the hand uid to discard): removes its frozen token for no Actions |
| `choose` | while a `question` is open | `option`: the `id` of one of its options (or of its `skip`); nothing else is taken. See "Questions" |

`targets` is a list of target slots (an empty optional slot is `[]`, never `null`), each a list of references
`{"kind":"creature|building|landscape|lane|discard_card|hand_card|player","player":0,"lane":1,"card":0}`
(`player` = whose side, `lane` for board things, `card` = uid for card piles, and for a **Building** in a Lane with extra Buildings (Burly Lumberjack): the extra Building's uid, while a Lane's own Building has no `card`, so each Building in such a Lane can be chosen even when they share a name).

### Questions

Some cards stop the game until a player decides, and that player need not be the active one. The open choice is
`view.question` (sent to both seats; only the decider gets its options): who must answer (`player`), the card that asked
(`card`), and the question itself. The decider is the only seat in `awaiting`, and every other action is refused
(`illegal_action`) until they answer. There is no kind of choice to know: a client draws a question.

```jsonc
"question": {
  "player": 0,                                   // who must answer
  "card": "frozen-fish",                         // the card that asked: always shown
  "subject": { "uid": 31, "card": "the-pig", "owner": 0 },   // a second card it is about, if any
  "text": { "key": "question.target", "params": { "label": "Freeze", "optional": true, "what": "landscape" } },
  "answer": "board",                             // where it is answered, see below
  "options": [
    { "id": 0, "ref": { "kind": "landscape", "player": 1, "lane": 0 } },
    { "id": 1, "ref": { "kind": "landscape", "player": 0, "lane": 2 } } ],
  "skip": { "id": 2, "label": { "text": "Don't freeze a Landscape" } },    // the answer that declines, or absent
  "left": 2 }                                    // a multi-card pick: how many more are wanted
```

- **`text` and every `label` are words, not English:** a message `key` with `params`, which the client words from its
  catalogue (so translations work, as for error codes). A label can instead carry `text`, an English label that a card's
  data owns ("Don't freeze a Landscape"); the client looks it up in the catalogue (`label.*`) and shows it as written if
  it is not there. A parameter whose name ends in `_card` is a card id, worded as that card's name; the source card's name
  is always available as `name` and the subject's as `subject`.
- **`answer`** says where the question is answered, as the interaction guide's W1 to W4: `board` (click the options' `ref`:
  a `creature`, `landscape`, `lane` or `discard_card` with `player` and `lane` or `card`), `hand` (click the options' `ref` of
  kind `hand_card`; an option with a `label` instead is a button), `cards` (a pop-up of the options' `card`s, which are not
  on the table), or `buttons` (press the options' `label`).
- **An option** has an `id`, one of `ref`, `card` or `label`, a `role` (`danger` when it costs the player something), and a
  `result` (a message saying what it does, where that is known: moving damage says both Creatures' damage after).
- **Answering is always `{ "kind": "choose", "option": id }`**, with the `id` of an option or of the `skip`. A `choose` with
  no `option` is refused (`illegal_action`, reason `option_required`): the engine's own fields for an answer (`card`, `lane`,
  `targets`) are not sent in `legal` and are not taken over the wire. The `legal` list has one `{ "kind": "choose", "option": id }`
  for each option, in order.
- **Hidden information:** only the player who must answer is sent the options, the subject and `left`; the other player's
  `question` says who asks and what (`player`, `card`, `text`, `answer`), with an empty `options`.

The message keys and their parameters (the sentences are in `web/locales/en.json`):

| `text.key` | Params | Asked by |
|---|---|---|
| `question.discard` | `n` | discard cards from your hand (`discard`; `left` is `n`) |
| `question.ransom` | `min` | discard a card or take the effect (`ransom`) |
| `question.upkeep` | `n` | discard cards or destroy the card (`upkeep`) |
| `question.rebound` | | discard a card to return it (`rebound`) |
| `question.reveal`, `question.search` | | pick a revealed card, or one from the deck (`cards`) |
| `question.place` | | the Lane for the Building just taken (`place`; the subject is the Building) |
| `question.redirect`, `question.defend` | | a Creature to fight instead, or to take the Fight (`defend`'s subject is the attacker) |
| `question.move_damage` | `from_card`, `to_card` | how much damage to move; each option has a `result` |
| `question.move_mine`, `question.move_theirs` | | the empty Landscape to move to, on your side or your opponent's |
| `question.camel` | | put the leaving Creature (the subject) under a Camel, or not |
| `question.landscape` | `lane` | the Landscape type a Lane becomes; options are labelled `landscape.<type>` |
| `question.target` | `label`, `optional`, `what` | a trigger's target (`what` is the first option's kind) |
| `question.amount` | `options` | how much; options are labelled `question.amount_n` with `n` and `unit` |

As always, send one of the objects in `view.legal`.

**Limit:** `legal` lists at most 128 target choices per card, so a card with a very
wide choice (Patchy the Pumpkin with many Creatures) may offer only some of its
legal plays. The server still *accepts* any legal choice, so a client may
construct such a play from the same shape; a server-side "list all targets"
query is planned.

## Events

`events[]` entries are `{ "kind", "player", "card"?, "card_id"?, "lane"?, "amount"?, "cause"? }`. `cause` is `"burn"` on the `damage` and `hp_loss` events of the damage burning does at the start of a turn (they follow that turn's `turn_start`).
`card` is the instance uid and `card_id` names it, so you can describe a card you
never see in a view (a Creature that entered play and returned to a hand in the
same action). An opponent's `draw` has neither.
Kinds: `mulligan`, `keep_hand`, `turn_start`, `draw`, `play`, `replace`,
`attack`, `damage`, `hp_loss`, `heal` (a Creature healed `amount`), `hp_gain` (a player healed `amount`), `die`, `game_over`, `move`, `flip`, `ready`,
`bounce`, `destroy`, `return`, `deck_top`, `actions`, `floop`, `exhaust` (a Creature was exhausted by an effect, `card` and `lane`; not Flooped), `activate`,
`discard`, `steal`, `abilities`, `reveal` (a card in hand was shown), `remove` (the card `card`, owned by `player`, was removed from the game), `freeze` and `thaw` (a Landscape, `player` and `lane`, got or lost its frozen token), `burn` (a burn token went onto the Creature `card` in `lane`, or onto the player `player` when `card` is 0), `under` (the Creature `card`, owned by `player`, went underneath the Camel in `lane`, or underneath the Creature that replaced it when it has Gobble) and `retype` (a Landscape, `player` and `lane`, changed type: `amount` is 1 + its index in the list under the `question.landscape` question). Events are for
animation and the game log only: the view is always authoritative.

## Sandbox

A **sandbox** is a room that starts from a [scenario](scenario.md) (a position written as JSON) and accepts **edits**, for testing a
card or the UI and reproducing a bug. The room's kind is fixed when it is made: a sandbox cannot become a normal room, a normal
room cannot become one, and a sandbox code cannot be used with `join` (nor a normal code with `join_sandbox`), so the rule-bypassing
edits can never reach a real match. Nothing in a sandbox is counted in the statistics. It is on by default; `-sandbox=false`
(`CARDWARS_SANDBOX=0`) turns it off, and `create_sandbox` is then answered with `sandbox_off`.

| Client message | Fields | What it does |
|---|---|---|
| `create_sandbox` | `scenario` (the document), `log` (optional), `name` | makes the room and seats you in seat 0. With a `log` the game is built by replaying it (see "Recordings" below). The game exists at once, in the main phase at the start of the scenario's turn, so you can play your seat before anyone joins |
| `join_sandbox` | `room`, `name` | takes seat 1 (no deck: the scenario has them). Join from a second browser tab to play both seats |
| `edit` | `edit`, `seq` | changes the game without the rules (below). Either seat may; `seq` makes it stale-checked like an action |
| `export` | `at` (optional) | answers with an `exported` message: the game so far as a recording (below). `at` keeps only the first that many log entries |
| `export_position` | | answers with a `position` message: the game now as a **new scenario** (`position`) and what it could not write exactly (`dropped`, absent when nothing; each `{ "code": "snapshot_dropped", "params": { "path" }, "text" }`). Only at a clean point (`illegal_action` / `snapshot_not_now` otherwise). Both seats' hands and the deck order are in it. See [scenario.md](scenario.md#writing-a-position-the-snapshot) |
| `undo` | `seq` | takes back the last action or edit. Either seat may; stale-checked like an action. Refused with `illegal_action` / `nothing_to_undo` when nothing has been done since the scenario |
| `action`, `leave`, `rejoin` | | as in any room: the real rules apply to every action |

A sandbox room keeps a **log**: the scenario, and in order every action and edit that succeeded since, from either seat. The scenario, its
seed and the log reproduce the game exactly, because the engine is deterministic (`engine.Replay`). An `update` in a sandbox room carries
`log`, how many entries there are (what `undo` can take back; absent when 0). `undo` builds the game again from the scenario and the log
without its last entry, so every earlier state comes back exactly, edits included, and play goes on from there. An empty log is valid. A
game's log is capped at 5000 entries (`illegal_action` / `log_full` after that).

**Recordings, export, import and fork.** A recording is `{ "version": 1, "scenario": {...}, "log": [...] }`: the scenario exactly as it was given (the room
keeps the JSON it was sent) and the log. `export` answers with `{ "type": "exported", "export": <recording> }` to the asking seat only, and changes nothing. With
`at: k` it is the recording as it was after the first k entries (`illegal_action` / `bad_at` when k is not in 0 to the log's length). **Import** is
`create_sandbox` with a `log` beside the `scenario`: the room is built by replaying it, its log is that log (so it can be undone entry by entry), and an entry
that cannot be applied refuses the whole thing with an error `bad_log` (reason `log_entry_failed`, `params.index` the 0-based entry, `params.detail` why) and
creates nothing. **Fork** is an export at a point followed by an import of that: the new room continues from there and the original is untouched. A
recording is sent in one message, so one over 64 KiB cannot be imported. The recording's JSON is in `engine.Recording` (`recording.go`).

`hello` carries `data_version`, the version of the card data the server runs on. An export is stamped with it (`data_version`) and with `end`, the fingerprint of where
the log ends; an import (`create_sandbox` with a `log`) takes them back as `data_version` and `end`. A mismatch is not an error: `joined` carries `warnings`, a list of
problems (`scenario_alias`, `scenario_data_version`, `recording_data_version`, `recording_diverged`; see [scenario.md](scenario.md#versions-stamps-and-renamed-cards)), and the
game is made anyway. An entry that cannot be applied is `bad_log` as before, with `params.data_changed` when the recording was made on other card data.

`joined` carries `"sandbox": true`. Each seat is sent its own view, as always: a seat does not see the other's hand.

A scenario that is refused is answered with an `error` of code `bad_scenario`, `reason` the code of the first problem (see the table
in [scenario.md](scenario.md#what-is-refused)), `message` its English text, and `params`: that problem's params (`path` says where in
the document) and `problems`, the list of every problem found (up to 20, each `{ "code", "params", "text" }`). Nothing is created.

An **edit** is one of these `kind`s, each leaving the game legal or being refused with nothing changed (an error `bad_scenario`
with a `path` when what it builds is wrong, `illegal_action` with `edit_not_now` or `edit_bad` otherwise):

| `kind` | Fields | Effect |
|---|---|---|
| `give` | `seat`, `card` | a new copy of the card goes into the seat's hand |
| `put` | `seat`, `lane`, and `creature` or `building` (as in a scenario: `card`, `damage`, `exhausted`, `effects`) | it replaces the Creature (or Building) in that Lane. A Creature that would be dead is refused |
| `set_hp` | `seat`, `hp` (1 to 999) | the seat's Hit Points |
| `set_actions` | `actions` (0 to 20) | the active seat's Actions left |
| `set_landscape` | `seat`, `lane`, `landscape`, `face_down`, `frozen` | the Landscape's type and state |

An edit pays no cost, fires no trigger and announces nothing (the next `update` simply shows the new position; `seq` goes up by one).
The deck-list rule of a scenario does not apply: an edit may bring in any modelled card. Nothing can be edited while a question is open,
a card is waiting to be played, a Fight is being settled or the game is over (`edit_not_now`).

Limits: at most `MaxSandboxesPerAddr` (5) sandbox rooms per address and `MaxSandboxes` (100) in all, within `MaxRooms`; an idle room is removed
after the usual `RoomTTL`. The address is the first `X-Forwarded-For` entry (the Caddy image sets it) or the connection's. A message may be at
most 64 KiB, which is the practical limit of a scenario sent with `create_sandbox`.

## Statistics

`GET /api/stats` answers with the shared totals, grouped by topic. Nothing in it is about a person, a room or a game, and
games on a `-dev` server are not counted. The totals have a fixed shape (a counter that has not happened yet is `0`);
what grows with the game (per bot, per deck, per card) lists only what has happened. `v` is the version of the shape (3).

```jsonc
{
  "v": 3,
  "kept": true,
  "since": "2026-12-08",                         // the first day that is counted by day (see "By day")                                  // whether the totals survive a restart (the server has a database)
  "games": {
    "started":   { "total": 140, "bot": 90, "person": 50 },
    "completed": { "total": 120, "bot": 80, "person": 40 },   // reached a winner
    "abandoned": 20                              // a player left, or the room closed, before a winner
  },
  "results": {
    "player_wins": 75,                           // games against the bot that the player won
    "bot_wins": { "total": 45, "by_bot": { "heuristic": 31, "random": 14 } }
  },
  "plays": {
    "cards": { "total": 3800, "by_type": { "creature": 2411, "spell": 900, "building": 489 } },
    "floops": 903, "fights": 1500, "hero_abilities": 210
  },
  "combat": { "damage_dealt": 21000, "creatures_destroyed": 2300 },   // damage to Creatures and to players
  "decks": { "finn": { "started": 40, "won": 14 }, "custom": { "started": 22, "won": 10 } },   // by the starter deck's Hero
  "cards": { "played": { "corn-dog": 87, "blue-candy": 64 } }   // how often each card was played, by id
}
```

### By day

Every counter is also kept **per day**, in UTC (a day is `YYYY-MM-DD`), with nothing else: no player, room or game, only a day, a counter name and a
number (`stats_daily` in the database; in memory, since the server started, when there is none). The all-time totals above are unchanged and include
everything counted before there were days, so `since` says when day counting began: a range that starts earlier only has what was counted from `since`.

| Query | Answer |
|---|---|
| none | the all-time totals, as above (plus `since`) |
| `from`, `to` | the same report for those days alone (inclusive), with `"range": { "from", "to" }`. `from` alone runs to today; `to` alone starts at `since` |
| `daily=1` (with a range) | adds `"days": [...]`: one row for every day of the range, zero where nothing happened, each `{ "day", "games_started", "games_completed", "games_abandoned", "cards_played", "floops", "fights", "damage_dealt", "creatures_destroyed" }` |

A date that is not `YYYY-MM-DD`, a `from` after the `to`, or a range of more than 3660 days is `400` with the code `bad_range`. A range with nothing in it is an
ordinary answer with zeros. Version 3 only added the optional `since`, `range` and `days`, so a reader of version 2 keeps working.

`cards` grows with the card pool, so it lists only the cards that have been played. The database keeps the counters under flat names such as
`cards_played.creature`; the answer is built from them in `internal/stats/report.go`, which is also the one place a new stat
is added to the grouping (after its counter name in `events.go`).

Version 1 (a flat `counts` map of those dotted names, which only the home screen's footer line read, and that line is gone)
is no longer served; there is no promise of a stable format between versions.

## Running

```
go run ./cmd/cardwarsd -addr :8080          # production-like
go run ./cmd/cardwarsd -dev                 # also: client-chosen seeds, unmodelled decks
```

Flags: `-data`, `-bot-delay` (pause between bot moves, default 700 ms),
`-origins`, `-db` (a SQLite file for accounts and decks; the schema is created and brought up to date
at start, and nothing is kept without it), `-auth none|oauth` and `-public-url` (see "Signing in").

### Saved decks

A saved deck is `{id, name, hero, cards, landscapes, landscapes_chosen, created, updated, last_played, playable, problems}`. `last_played` is when a game last started with it (as the player's own deck, when creating or joining a room), or `null`; saving the deck leaves it. It is the player's own: it is never used in the shared statistics.
`cards` has one id per copy, the way the game takes a deck. `landscapes` are the four Landscapes it is played
with, one for each Lane in order (`[]` when the cards do not say), and `landscapes_chosen` says whether the
player picked them. To choose, send `landscapes` with exactly four of `cornfield`, `blue_plains`,
`useless_swamp`, `nice_lands`, `sandy_lands`, `icy_lands`, `lava_flats`; leave it out (or send `[]`) to let the cards decide,
as the starter decks do. A card whose Landscape is not among the four can be hard or impossible to play (it
needs as many face-up Landscapes of its type as it costs), but that does not stop the deck being played; the
client warns about it. Saving accepts work in progress: only a deck that makes no sense is refused
(`422`: an unknown card, a Hero among the cards, a Hero that is not one, more than 3 copies of a card, more than
120 cards, `landscapes` that are not four real ones), so a half-built deck can be kept. `playable` says whether it can be played, and `problems` is a list of problems (code, params, English text) saying
what stops it (no Hero, fewer than 40 cards, Landscapes the cards cannot decide and the player has not chosen, rules not implemented yet). A name
is trimmed to 40 characters (a blank one stays blank: the client says "Untitled deck" in the player's language); a player may keep 50 decks (`409` past that). A request that changes something
must carry `application/json` and, if it has an `Origin`, be from this site or an allowed web client.

### Deck shelf settings

`GET`/`PUT /api/my/deck-prefs` carry `{"favorites": [...], "hide_starters": false, "sort": "", "played": {...}}`, what the home screen's deck shelf
remembers for a signed-in player (a guest's are kept in the browser's local storage, in the same shape, and are shared with nobody).
`favorites` names decks as the shelf does: `"my:<id>"` for a saved deck, `"<Set> <Name>"` (the words that ask for it) for a starter; a name whose deck is gone is simply not shown.
`sort` is `""` (the default: most recently played first once there are more than 8 saved decks, else the game's order), `game`, `recent`, `name` or `edited`.
`played` is when a starter deck was last played (Unix seconds); a saved deck's time is `last_played` on the deck. `PUT` replaces all of it, drops repeated favorites and refuses (`422`)
an unknown sort, an empty or over-long name, more than 100 favorites or 50 played decks, and (`400`) a field it does not know. A guest's request is `401`.

### Signing in

`-auth oauth` needs `-db`, `-public-url` (where browsers reach the server, e.g. `https://cards.example.com`)
and credentials for at least one provider in the environment: `CARDWARS_DISCORD_CLIENT_ID` and
`CARDWARS_DISCORD_CLIENT_SECRET`, `CARDWARS_GITHUB_CLIENT_ID` and `CARDWARS_GITHUB_CLIENT_SECRET`. Register
the app with the provider and give it the callback `<public-url>/api/auth/callback/discord` (or `/github`).
Only the provider's id for the person and a display name are kept: no email, no password. Sessions last 30
days; the cookie is `HttpOnly` and `SameSite=Lax`, and over https `Secure` with a `__Host-` name. Idle rooms are removed after 30 minutes; a room survives a dropped
connection until then.

Not yet built: accounts, matchmaking, spectators, turn timers, resign (use
`leave`), persistence of games across a server restart.
