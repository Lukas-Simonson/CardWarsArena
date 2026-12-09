-- What the home screen's deck shelf remembers per player. last_played is when a game last started with the deck
-- (0 for never); it is the player's own and is not used in any shared statistics.
ALTER TABLE decks ADD COLUMN last_played INTEGER NOT NULL DEFAULT 0;

-- The shelf's settings as a JSON object (favorites, hidden starter decks, sort order, when starters were last played).
-- One row per player; no row means the defaults.
CREATE TABLE deck_prefs (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    data    TEXT NOT NULL
);
