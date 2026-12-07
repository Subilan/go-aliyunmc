-- create "player_events" table
CREATE TABLE `player_events` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `uuid` varchar(36) NOT NULL,
  `name` varchar(16) NOT NULL,
  `event_type` varchar(16) NOT NULL,
  `occurred_at` datetime(3) NOT NULL,
  `created_at` datetime(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE INDEX `idx_player_events_identity` (`uuid`, `event_type`, `occurred_at`)
) CHARSET utf8mb4 COLLATE utf8mb4_general_ci;
