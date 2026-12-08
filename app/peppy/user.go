// Package peppy implements the osu! API as defined on the osu-api repository wiki (https://github.com/ppy/osu-api/wiki).
package peppy

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"strings"

	"github.com/RealistikOsu/RealistikAPI/common"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"github.com/thehowl/go-osuapi"
	"github.com/valyala/fasthttp"
	"zxq.co/ripple/ocl"
)

// R is a redis client.
var R *redis.Client

// GetUser retrieves general user information.
func GetUser(c *fasthttp.RequestCtx, db *sqlx.DB) {
	if query(c, "u") == "" {
		json(c, 200, defaultResponse)
		return
	}
	var user osuapi.User
	whereClause, p := genUser(c, db)
	whereClause = "WHERE " + whereClause

	mode := genmode(query(c, "m"))

	err := db.QueryRow(fmt.Sprintf(
		`SELECT
			users.id, users.username,
			users_stats.playcount_%s, users_stats.ranked_score_%s, users_stats.total_score_%s,
			users_stats.pp_%s, users_stats.avg_accuracy_%s,
			users.country
		FROM users
		LEFT JOIN users_stats ON users_stats.id = users.id
		%s
		LIMIT 1`,
		mode, mode, mode, mode, mode, whereClause,
	), p).Scan(
		&user.UserID, &user.Username,
		&user.Playcount, &user.RankedScore, &user.TotalScore,
		&user.PP, &user.Accuracy,
		&user.Country,
	)
	if err != nil {
		json(c, 200, defaultResponse)
		if err != sql.ErrNoRows {
			common.Err(c, err)
		}
		return
	}

	ctx := context.Background()
	pipe := R.Pipeline()
	rank := pipe.ZRevRank(ctx, "ripple:leaderboard:"+mode, strconv.Itoa(user.UserID))
	countryRank := pipe.ZRevRank(ctx, "ripple:leaderboard:"+mode+":"+strings.ToLower(user.Country), strconv.Itoa(user.UserID))
	pipe.Exec(ctx)
	user.Rank = int(rank.Val()) + 1
	user.CountryRank = int(countryRank.Val()) + 1
	user.Level = ocl.GetLevelPrecise(user.TotalScore)

	json(c, 200, []osuapi.User{user})
}
