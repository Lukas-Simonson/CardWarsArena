-- The same anonymous counters as `stats`, one row per day (UTC, YYYY-MM-DD): a day, a name and a number, nothing else.
-- Writes add to the number, so they never overwrite one another. `stats` keeps the all-time totals, including what was counted
-- before there were days.
CREATE TABLE stats_daily (
    day   TEXT NOT NULL,
    name  TEXT NOT NULL,
    value INTEGER NOT NULL,
    PRIMARY KEY (day, name)
);
