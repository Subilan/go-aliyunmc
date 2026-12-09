-- modify "survey_submissions" table
ALTER TABLE `survey_submissions` ADD COLUMN `deleted_at` datetime(3) NULL;
ALTER TABLE `survey_submissions` ADD INDEX `idx_survey_submissions_deleted_at` (`deleted_at`);
