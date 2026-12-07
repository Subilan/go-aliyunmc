-- modify "player_events" table
ALTER TABLE `player_events` ADD INDEX `idx_player_events_occurred_at` (`occurred_at`);
