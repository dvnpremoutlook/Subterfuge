-- Order logs: every order each seat gave, which replays a game exactly in
-- the engine (also in the browser, compiled to WebAssembly). One row per
-- recorder flush; chunks are numbered from 0.
CREATE TABLE orders (
  game_id bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  chunk   int NOT NULL,
  t       real NOT NULL,   -- game hour of the flush: the log is complete up to here
  data    jsonb NOT NULL,  -- [OrderRec, ...] (engine/orderlog.go)
  PRIMARY KEY (game_id, chunk)
);
