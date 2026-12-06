-- create "whitelist_entries" table
CREATE TABLE `whitelist_entries` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `uuid` varchar(36) NOT NULL,
  `name` varchar(16) NOT NULL,
  `active` bool NOT NULL DEFAULT 1,
  `created_at` datetime(3) NULL,
  `updated_at` datetime(3) NULL,
  PRIMARY KEY (`id`),
  INDEX `idx_whitelist_entries_active` (`active`),
  INDEX `idx_whitelist_entries_name` (`name`),
  UNIQUE INDEX `idx_whitelist_entries_uuid` (`uuid`)
) CHARSET utf8mb4 COLLATE utf8mb4_general_ci;
