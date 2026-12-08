-- create "surveys" table
CREATE TABLE `surveys` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `created_at` datetime(3) NOT NULL,
  `updated_at` datetime(3) NOT NULL,
  `deleted_at` datetime(3) NULL,
  `title` varchar(200) NOT NULL,
  `description` text NOT NULL,
  `version` bigint NOT NULL DEFAULT 1,
  `visibility` varchar(16) NOT NULL DEFAULT 'site',
  `max_submissions` bigint NOT NULL DEFAULT 1,
  `enabled` bool NOT NULL,
  `skin` varchar(16) NOT NULL DEFAULT 'heroui',
  `public_token` varchar(32) NOT NULL,
  `created_by` bigint unsigned NOT NULL,
  PRIMARY KEY (`id`),
  INDEX `idx_surveys_deleted_at` (`deleted_at`),
  INDEX `idx_surveys_enabled` (`enabled`),
  UNIQUE INDEX `idx_surveys_public_token` (`public_token`)
) CHARSET utf8mb4 COLLATE utf8mb4_general_ci;
-- create "survey_submissions" table
CREATE TABLE `survey_submissions` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `survey_id` bigint unsigned NOT NULL,
  `version_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NULL,
  `ip` varchar(45) NOT NULL DEFAULT '',
  `answers` longtext NOT NULL,
  `created_at` datetime(3) NOT NULL,
  PRIMARY KEY (`id`),
  INDEX `idx_survey_submissions_survey_ip` (`survey_id`, `ip`),
  INDEX `idx_survey_submissions_survey_user` (`survey_id`, `user_id`),
  INDEX `idx_survey_submissions_version_id` (`version_id`)
) CHARSET utf8mb4 COLLATE utf8mb4_general_ci;
-- create "survey_versions" table
CREATE TABLE `survey_versions` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `survey_id` bigint unsigned NOT NULL,
  `version` bigint NOT NULL,
  `title` varchar(200) NOT NULL,
  `description` text NOT NULL,
  `questions` longtext NOT NULL,
  `created_by` bigint unsigned NOT NULL,
  `created_at` datetime(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE INDEX `idx_survey_versions_survey_version` (`survey_id`, `version`)
) CHARSET utf8mb4 COLLATE utf8mb4_general_ci;
