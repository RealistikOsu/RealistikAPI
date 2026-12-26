package v1

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/RealistikOsu/RealistikAPI/common"
	"gopkg.in/thehowl/go-osuapi.v1"
	"zxq.co/x/getrank"
)

// Score is a score done on Ripple.
type Score struct {
	ID           int                  `json:"id"`
	BeatmapMD5   string               `json:"beatmap_md5"`
	Score        int64                `json:"score"`
	MaxCombo     int                  `json:"max_combo"`
	FullCombo    bool                 `json:"full_combo"`
	Mods         int                  `json:"mods"`
	Count300     int                  `json:"count_300"`
	Count100     int                  `json:"count_100"`
	Count50      int                  `json:"count_50"`
	CountGeki    int                  `json:"count_geki"`
	CountKatu    int                  `json:"count_katu"`
	CountMiss    int                  `json:"count_miss"`
	Time         common.UnixTimestamp `json:"time"`
	PlayMode     int                  `json:"play_mode"`
	Accuracy     float64              `json:"accuracy"`
	PP           float32              `json:"pp"`
	Rank         string               `json:"rank"`
	Completed    int                  `json:"completed"`
	PlaybackRate float32              `json:"playback_rate"`
}

// beatmapScore is to differentiate from userScore, as beatmapScore contains
// also an user, while userScore contains the beatmap.
type beatmapScore struct {
	Score
	User userData `json:"user"`
}

type scoresResponse struct {
	common.ResponseBase
	Scores []beatmapScore `json:"scores"`
}

const scoreSelectBase = `
SELECT
	scores%[1]s.id, scores%[1]s.beatmap_md5, scores%[1]s.score,
	scores%[1]s.max_combo, scores%[1]s.full_combo, scores%[1]s.mods,
	scores%[1]s.300_count, scores%[1]s.100_count, scores%[1]s.50_count,
	scores%[1]s.gekis_count, scores%[1]s.katus_count, scores%[1]s.misses_count,
	scores%[1]s.time, scores%[1]s.play_mode, scores%[1]s.accuracy, scores%[1]s.pp,
	scores%[1]s.completed, scores%[1]s.mods_json,

	users.id, users.username, users.register_datetime, users.privileges,
	users.latest_activity, user_profiles.username_aka, users.country, COALESCE(users.name_decoration, '')
FROM %[2]s
INNER JOIN users ON users.id = scores%[1]s.userid
INNER JOIN user_profiles ON user_profiles.user_id = scores%[1]s.userid
`

// ScoresGET retrieves the top scores for a certain beatmap.
func ScoresGET(md common.MethodData) common.CodeMessager {
	var (
		where = new(common.WhereClause)
		r     scoresResponse
	)
	pm := md.Ctx.Request.URI().QueryArgs().PeekMulti
	switch {
	case md.Query("md5") != "":
		where.In("beatmap_md5", pm("md5")...)
	case md.Query("b") != "":
		var md5 string
		err := md.DB.Get(&md5, "SELECT beatmap_md5 FROM beatmaps WHERE beatmap_id = ? LIMIT 1", md.Query("b"))
		switch {
		case err == sql.ErrNoRows:
			r.Code = 200
			return r
		case err != nil:
			md.Err(err)
			return Err500
		}
		where.Where("beatmap_md5 = ?", md5)
	}

	if where.Clause == "" && md.Query("id") == "" {
		return ErrMissingField("must specify at least one queried item")
	}

	rx_ap := common.Int(md.Query("rx"))
	if id := md.Query("id"); id != "" {
		// An id that isn't there keeps the asked rx, and finds nothing either way.
		md.DB.Get(&rx_ap, "SELECT variant FROM scores_new WHERE id = ?", common.Int(id))
	}
	table := "scores" + rxTableSuffix(rx_ap)

	where.In(table+".id", pm("id")...)

	sort := common.Sort(md, common.SortConfiguration{
		Default: table + ".pp DESC, " + table + ".score DESC",
		Table:   table,
		Allowed: []string{"pp", "score", "accuracy", "id"},
	})
	where.WhereRaw(` ` + table + `.completed = '3' AND ` + md.User.OnlyUserPublic(false) + ` ` +
		genModeClause(md) + ` ` + sort + common.Paginate(md.Query("p"), md.Query("l"), 100))

	rows, err := md.DB.Query(fmt.Sprintf(scoreSelectBase, rxTableSuffix(rx_ap), stableScores(rx_ap))+where.Clause, where.Params...)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		var (
			s        beatmapScore
			u        userData
			modsJSON []byte
		)
		err := rows.Scan(
			&s.ID, &s.BeatmapMD5, &s.Score.Score,
			&s.MaxCombo, &s.FullCombo, &s.Mods,
			&s.Count300, &s.Count100, &s.Count50,
			&s.CountGeki, &s.CountKatu, &s.CountMiss,
			&s.Time, &s.PlayMode, &s.Accuracy, &s.PP,
			&s.Completed, &modsJSON,

			&u.ID, &u.Username, &u.RegisteredOn, &u.Privileges,
			&u.LatestActivity, &u.UsernameAKA, &u.Country, &u.NameDecoration,
		)
		if err != nil {
			md.Err(err)
			continue
		}
		s.User = u
		s.PlaybackRate = common.PlaybackRate(s.Mods, modsJSON)
		s.Rank = strings.ToUpper(getrank.GetRank(
			osuapi.Mode(s.PlayMode),
			osuapi.Mods(s.Mods),
			s.Accuracy,
			s.Count300,
			s.Count100,
			s.Count50,
			s.CountMiss,
		))
		r.Scores = append(r.Scores, s)
	}
	r.Code = 200
	return r
}

// modeNames maps a mode ID (0-3) to its DB column suffix / redis key segment.
var modeNames = [...]string{"std", "taiko", "ctb", "mania"}

// modeName returns the mode name for the given mode ID, defaulting to "std"
// for anything out of range.
func modeName(m int) string {
	return modeNames[statsMode(m)]
}

// statsMode and statsVariant give the user_stats key for a request's mode and rx, where anything unknown means osu!
// and vanilla.
func statsMode(m int) int {
	if m < 0 || m >= len(modeNames) {
		return 0
	}
	return m
}

func statsVariant(rx int) int {
	if rx == 1 || rx == 2 {
		return rx
	}
	return 0
}

// stableScores is what a query that names its scores after rxTableSuffix reads from.
func stableScores(rx int) string {
	return common.StableScores(statsVariant(rx), "scores"+rxTableSuffix(rx))
}

// rxTableSuffix maps an rx query param (0 = vanilla, 1 = relax, 2 =
// autopilot) to the redis-key suffix used to pick the right variant, and the
// name a query gives its scores (e.g. "scores" vs "scores_relax").
func rxTableSuffix(rx int) string {
	switch rx {
	case 1:
		return "_relax"
	case 2:
		return "_ap"
	default:
		return ""
	}
}

func genModeClause(md common.MethodData) string {
	return genModeClauseColumn(md, "play_mode")
}

func genModeClauseColumn(md common.MethodData, column string) string {
	var modeClause string
	if md.Query("mode") != "" {
		m, err := strconv.Atoi(md.Query("mode"))
		if err == nil && m >= 0 && m <= 3 {
			modeClause = fmt.Sprintf("AND "+column+" = '%d'", m)
		}
	}
	return modeClause
}
