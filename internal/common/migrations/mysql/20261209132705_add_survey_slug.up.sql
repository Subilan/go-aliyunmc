-- modify "surveys" table
ALTER TABLE `surveys` ADD COLUMN `slug` varchar(64) NULL AFTER `public_token`, ADD UNIQUE INDEX `idx_surveys_slug` (`slug`);
