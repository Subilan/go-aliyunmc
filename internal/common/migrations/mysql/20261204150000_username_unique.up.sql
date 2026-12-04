-- 用户名唯一性从 (deleted_at, username) 收敛到 username：
-- 旧复合索引里活跃用户的 deleted_at 是 NULL，而唯一索引不比较 NULL，
-- 因此它既不阻止两个活跃同名用户，也不阻止复用已注销用户的用户名。
-- 新索引让软删除的行继续占用用户名，注销后不能重新注册。
-- 先建新索引再删旧索引：若库中仍有重名导致 ADD 失败，旧索引仍然可用。
-- 重名定位：SELECT username, COUNT(*) FROM users GROUP BY username HAVING COUNT(*) > 1;
ALTER TABLE `users` ADD UNIQUE INDEX `idx_username` (`username`);

ALTER TABLE `users` DROP INDEX `idx_username_deleted_at`;
