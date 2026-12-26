package common

import "fmt"

// Lazer's names for what stable calls these counts, which depend on the mode.
func hitCount(names ...string) string {
	count := func(name string) string {
		return "COALESCE(JSON_VALUE(statistics, '$." + name + "' RETURNING SIGNED), 0)"
	}
	return fmt.Sprintf("CASE ruleset_id WHEN 2 THEN %s WHEN 3 THEN %s ELSE %s END",
		count(names[0]), count(names[1]), count(names[2]))
}

// StableScores is stable's plays of one variant (0 = vanilla, 1 = relax, 2 = autopilot) for a FROM clause, with the
// columns under the names this API gives them.
func StableScores(variant int, alias string) string {
	return fmt.Sprintf(`(SELECT id, user_id AS userid, beatmap_md5, legacy_total_score AS score, max_combo, full_combo,
		legacy_mods AS mods, mods AS mods_json, ruleset_id AS play_mode, status AS completed, pp, ended_at, watched_count,
		ROUND(accuracy * 100, 12) AS accuracy, UNIX_TIMESTAMP(ended_at) AS time,
		%s AS 300_count, %s AS 100_count, %s AS 50_count, %s AS gekis_count, %s AS katus_count, %s AS misses_count
	FROM scores_new WHERE client = 0 AND variant = %d) %s`,
		hitCount("great", "great", "great"), hitCount("large_tick_hit", "ok", "ok"),
		hitCount("small_tick_hit", "meh", "meh"), hitCount("geki", "perfect", "geki"),
		hitCount("small_tick_miss", "good", "katu"), hitCount("miss", "miss", "miss"), variant, alias)
}
