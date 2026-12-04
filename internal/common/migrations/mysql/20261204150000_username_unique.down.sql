-- 回滚到复合索引 (deleted_at, username)。回滚后同名用户可被重新注册。
ALTER TABLE `users` ADD UNIQUE INDEX `idx_username_deleted_at` (`deleted_at`, `username`);

ALTER TABLE `users` DROP INDEX `idx_username`;
