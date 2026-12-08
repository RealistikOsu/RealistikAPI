package v1

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"

	redis "github.com/redis/go-redis/v9"

	"github.com/RealistikOsu/RealistikAPI/common"
	"zxq.co/ripple/ocl"
)

type leaderboardUser struct {
	userData
	ChosenMode    modeData `json:"chosen_mode"`
	PlayStyle     int      `json:"play_style"`
	FavouriteMode int      `json:"favourite_mode"`
}

type leaderboardResponse struct {
	common.ResponseBase
	Users []leaderboardUser `json:"users"`
}

// The totals are the chosen variant's, but replays watched and total hits have always been the vanilla ones.
// STRAIGHT_JOIN keeps user_stats first, so the sort happens before the joins and not after them.
const lbUserQuery = `
		SELECT STRAIGHT_JOIN
			users.id, users.username, users.register_datetime, users.privileges, users.latest_activity, users.coins,

			user_profiles.username_aka, users.country, COALESCE(users.name_decoration, ''),
			user_profiles.play_style, user_profiles.favourite_mode,

			s.ranked_score, s.total_score, s.playcount,
			vn.replays_watched, vn.total_hits,
			s.accuracy, s.pp
		FROM user_stats s
		INNER JOIN users ON users.id = s.user_id
		INNER JOIN user_profiles ON user_profiles.user_id = s.user_id
		INNER JOIN user_stats vn ON vn.user_id = s.user_id AND vn.client = 0 AND vn.variant = 0 AND vn.mode = s.mode
		WHERE s.client = 0 AND s.variant = ? AND s.mode = ? AND `

const lbCoinsUserQuery = `
		SELECT
			users.id, users.username, users.register_datetime, users.privileges, users.latest_activity, users.coins,

			user_profiles.username_aka, users.country, COALESCE(users.name_decoration, ''),
			user_profiles.play_style, user_profiles.favourite_mode

		FROM users
		INNER JOIN user_profiles ON user_profiles.user_id = users.id `

func getScoreLb(mode int, rx int, p int, l int, country string, sorted string, md *common.MethodData) []leaderboardUser {
	query := lbUserQuery + "(users.privileges & 3) >= 3"
	args := []interface{}{statsVariant(rx), statsMode(mode)}
	if country != "" {
		query += " AND users.country = ?"
		args = append(args, country)
	}
	query += fmt.Sprintf(" ORDER BY s.ranked_score DESC, s.pp DESC LIMIT %d, %d", p*l, l)

	rows, err := md.DB.Query(query, args...)
	if err != nil {
		md.Err(err)
		return make([]leaderboardUser, 0)
	}
	defer rows.Close()
	var users []leaderboardUser
	for i := 1; rows.Next(); i++ {
		u := leaderboardUser{}
		err := rows.Scan(
			&u.ID, &u.Username, &u.RegisteredOn, &u.Privileges, &u.LatestActivity, &u.Coins,

			&u.UsernameAKA, &u.Country, &u.NameDecoration, &u.PlayStyle, &u.FavouriteMode,

			&u.ChosenMode.RankedScore, &u.ChosenMode.TotalScore, &u.ChosenMode.PlayCount,
			&u.ChosenMode.ReplaysWatched, &u.ChosenMode.TotalHits,
			&u.ChosenMode.Accuracy, &u.ChosenMode.PP,
		)
		if err != nil {
			md.Err(err)
			continue
		}
		u.ChosenMode.Level = ocl.GetLevelPrecise(int64(u.ChosenMode.TotalScore))
		users = append(users, u)
	}
	return users

}

func getCoinLb(p int, l int, country string, sorted string, md *common.MethodData) []leaderboardUser {
	var query, whereClause string

	if country != "" {
		whereClause = " AND users.country = ?"
	}
	query = fmt.Sprintf(lbCoinsUserQuery+"WHERE (users.privileges & 3) >= 3"+whereClause+" ORDER BY users.coins DESC LIMIT %d, %d", p*l, l)

	var rows *sql.Rows
	var err error
	if country != "" {
		rows, err = md.DB.Query(query, country)
	} else {
		rows, err = md.DB.Query(query)
	}
	if err != nil {
		md.Err(err)
		return make([]leaderboardUser, 0)
	}
	defer rows.Close()
	var users []leaderboardUser
	for i := 1; rows.Next(); i++ {
		u := leaderboardUser{}
		err := rows.Scan(
			&u.ID, &u.Username, &u.RegisteredOn, &u.Privileges, &u.LatestActivity, &u.Coins,

			&u.UsernameAKA, &u.Country, &u.NameDecoration, &u.PlayStyle, &u.FavouriteMode,
		)
		if err != nil {
			md.Err(err)
			continue
		}
		users = append(users, u)
	}
	return users

}

// LeaderboardGET gets the leaderboard.
func LeaderboardGET(md common.MethodData) common.CodeMessager {
	mode := common.Int(md.Query("mode"))
	m := modeName(mode)

	// md.Query.Country
	p := common.Int(md.Query("p")) - 1
	if p < 0 {
		p = 0
	}
	l := common.InString(1, md.Query("l"), 500, 50)
	sorted := md.Query("sort")
	rx := common.Int(md.Query("rx"))
	country := md.Query("country")

	key := "ripple:leaderboard:" + m
	if rx == 1 {
		key = "ripple:leaderboard_relax:" + m
	}
	if rx == 2 {
		key = "ripple:leaderboard_ap:" + m
	}
	if country != "" {
		key += ":" + strings.ToLower(country)
	}
	if sorted == "" {
		sorted = "pp"
	}

	if sorted == "score" {
		response := leaderboardResponse{Users: getScoreLb(mode, rx, p, l, country, sorted, &md)}
		response.Code = 200
		return response
	}
	if sorted == "coins" {
		response := leaderboardResponse{Users: getCoinLb(p, l, country, sorted, &md)}
		response.Code = 200
		return response
	}

	results, err := md.R.ZRevRange(context.Background(), key, int64(p*l), int64(p*l+l-1)).Result()
	if err != nil {
		md.Err(err)
		return Err500
	}

	var resp leaderboardResponse
	resp.Code = 200

	if len(results) == 0 {
		return resp
	}

	query, params, _ := sqlx.In(lbUserQuery+"s.user_id IN (?) ORDER BY s.pp DESC, s.ranked_score DESC",
		statsVariant(rx), statsMode(mode), results)
	rows, err := md.DB.Query(query, params...)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	var users []leaderboardUser
	for rows.Next() {
		var u leaderboardUser
		err := rows.Scan(
			&u.ID, &u.Username, &u.RegisteredOn, &u.Privileges, &u.LatestActivity, &u.Coins,

			&u.UsernameAKA, &u.Country, &u.NameDecoration, &u.PlayStyle, &u.FavouriteMode,

			&u.ChosenMode.RankedScore, &u.ChosenMode.TotalScore, &u.ChosenMode.PlayCount,
			&u.ChosenMode.ReplaysWatched, &u.ChosenMode.TotalHits,
			&u.ChosenMode.Accuracy, &u.ChosenMode.PP,
		)
		if err != nil {
			md.Err(err)
			continue
		}
		u.ChosenMode.Level = ocl.GetLevelPrecise(int64(u.ChosenMode.TotalScore))
		users = append(users, u)
	}

	fillLeaderboardRanks(md.R, leaderboardKeyPrefix(rx), m, users)
	resp.Users = users
	return resp
}

// leaderboardKeyPrefix returns the redis sorted-set key prefix used for both
// global and per-country rank lookups for the given relax/autopilot mode.
func leaderboardKeyPrefix(rx int) string {
	switch rx {
	case 1:
		return "ripple:leaderboard_relax:"
	case 2:
		return "ripple:leaderboard_ap:"
	default:
		return "ripple:leaderboard:"
	}
}

// fillLeaderboardRanks batches all global/country ZREVRANK lookups for the
// given users into a single redis pipeline round-trip, instead of issuing up
// to two blocking requests per user.
func fillLeaderboardRanks(r *redis.Client, keyPrefix, mode string, users []leaderboardUser) {
	if len(users) == 0 {
		return
	}

	ctx := context.Background()
	pipe := r.Pipeline()

	globalCmds := make([]*redis.IntCmd, len(users))
	countryCmds := make([]*redis.IntCmd, len(users))
	for i, u := range users {
		globalCmds[i] = pipe.ZRevRank(ctx, keyPrefix+mode, strconv.Itoa(u.ID))
		if u.Country != "" {
			countryCmds[i] = pipe.ZRevRank(ctx, keyPrefix+mode+":"+strings.ToLower(u.Country), strconv.Itoa(u.ID))
		}
	}
	if _, err := pipe.Exec(ctx); err != nil && err != redis.Nil {
		common.GenericError(err)
		return
	}

	for i := range users {
		if v, err := globalCmds[i].Result(); err == nil {
			rank := int(v) + 1
			users[i].ChosenMode.GlobalLeaderboardRank = &rank
		}
		if countryCmds[i] != nil {
			if v, err := countryCmds[i].Result(); err == nil {
				rank := int(v) + 1
				users[i].ChosenMode.CountryLeaderboardRank = &rank
			}
		}
	}
}

// fillUserLevelsAndRanks works out one user's level in every mode, and fetches
// their global and country ranks in a single redis pipeline.
func fillUserLevelsAndRanks(r *redis.Client, stats *generalStats, user int, country string) {
	ctx := context.Background()
	pipe := r.Pipeline()
	member := strconv.Itoa(user)

	type pendingRank struct {
		stats           *modeData
		global, country *redis.IntCmd
	}
	var pending []pendingRank
	for rx := range 3 {
		for mode, name := range modeNames {
			m := stats.at(rx, mode)
			m.Level = ocl.GetLevelPrecise(int64(m.TotalScore))
			key := leaderboardKeyPrefix(rx) + name
			pending = append(pending, pendingRank{
				m,
				pipe.ZRevRank(ctx, key, member),
				pipe.ZRevRank(ctx, key+":"+strings.ToLower(country), member),
			})
		}
	}
	// Each command carries its own error.
	pipe.Exec(ctx)

	for _, p := range pending {
		p.stats.GlobalLeaderboardRank = position(p.global)
		p.stats.CountryLeaderboardRank = position(p.country)
	}
}

func position(cmd *redis.IntCmd) *int {
	if cmd.Err() == redis.Nil {
		return nil
	}
	x := int(cmd.Val()) + 1
	return &x
}
