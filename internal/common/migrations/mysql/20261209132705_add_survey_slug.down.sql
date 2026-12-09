-- reverse: modify "surveys" table
ALTER TABLE `surveys` DROP INDEX `idx_surveys_slug`, DROP COLUMN `slug`;
