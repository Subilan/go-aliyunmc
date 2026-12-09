-- reverse: modify "survey_submissions" table
ALTER TABLE `survey_submissions` DROP INDEX `idx_survey_submissions_deleted_at`;
ALTER TABLE `survey_submissions` DROP COLUMN `deleted_at`;
