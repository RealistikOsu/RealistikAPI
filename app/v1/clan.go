package v1

import (
	"database/sql"
	"fmt"
	"math"
	"sort"

	"github.com/RealistikOsu/RealistikAPI/common"
)

type singleClan struct {
	ID          int    `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Tag         string `json:"tag"`
	Icon        string `json:"icon"`
}

type multiClanData struct {
	common.ResponseBase
	Clans []singleClan `json:"clans"`
}

// clansGET retrieves all the clans on this ripple instance.
func ClansGET(md common.MethodData) common.CodeMessager {
	var (
		r    multiClanData
		rows *sql.Rows
		err  error
	)
	if md.Query("id") != "" {
		rows, err = md.DB.Query("SELECT id, name, description, tag, icon FROM clans WHERE id = ? LIMIT 1", md.Query("id"))
	} else {
		rows, err = md.DB.Query("SELECT id, name, description, tag, icon FROM clans " + common.Paginate(md.Query("p"), md.Query("l"), 50))
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		nc := singleClan{}
		err = rows.Scan(&nc.ID, &nc.Name, &nc.Description, &nc.Tag, &nc.Icon)
		if err != nil {
			md.Err(err)
		}
		r.Clans = append(r.Clans, nc)
	}
	if err := rows.Err(); err != nil {
		md.Err(err)
	}
	r.ResponseBase.Code = 200
	return r
}

type clanMembersData struct {
	common.ResponseBase
	Members []userNotFullResponse `json:"members"`
}

// get total stats of clan. later.
type totalStats struct {
	common.ResponseBase
	ClanID     int      `json:"id"`
	ChosenMode modeData `json:"chosen_mode"`
	Rank       int      `json:"rank"`
}
type clanLbSingle struct {
	ID          int      `json:"id,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tag         string   `json:"tag"`
	Icon        string   `json:"icon"`
	ChosenMode  modeData `json:"chosen_mode"`
	Rank        int      `json:"rank"`
}

type megaStats struct {
	common.ResponseBase
	Clans []clanLbSingle `json:"clans"`
}

// clanStatsQuery returns every member of every clan with the chosen mode's
// stats, best first, so that one query serves all the clans.
const clanStatsQuery = `SELECT uc.clan, s.pp, s.ranked_score, s.total_score, s.playcount
FROM user_clans uc
INNER JOIN users ON users.id = uc.user
INNER JOIN user_stats s ON s.user_id = uc.user AND s.client = 0 AND s.variant = ? AND s.mode = ?
WHERE users.privileges & 1 = 1
ORDER BY s.pp DESC`

// loadClanStats aggregates each clan's weighted pp (0.95 decay per rank
// position, matching the per-clan pp weighting used elsewhere) plus ranked
// score/total score/playcount totals for the given mode.
func loadClanStats(md common.MethodData, rx int, mode int) (map[int]modeData, error) {
	rows, err := md.DB.Query(clanStatsQuery, statsVariant(rx), statsMode(mode))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stats := make(map[int]modeData)
	counted := make(map[int]int)
	for rows.Next() {
		var clan, pp, playcount int
		var rankedScore, totalScore uint64
		if err := rows.Scan(&clan, &pp, &rankedScore, &totalScore, &playcount); err != nil {
			return nil, err
		}
		d := stats[clan]
		d.PP += int(float64(pp) * math.Pow(0.95, float64(counted[clan])))
		d.RankedScore += rankedScore
		d.TotalScore += totalScore
		d.PlayCount += playcount
		stats[clan] = d
		counted[clan]++
	}
	return stats, rows.Err()
}

func AllClanStatsGET(md common.MethodData) common.CodeMessager {
	var (
		r    megaStats
		rows *sql.Rows
		err  error
	)
	p := common.Int(md.Query("p")) - 1
	if p < 0 {
		p = 0
	}
	l := common.InString(1, md.Query("l"), 500, 50)
	rows, err = md.DB.Query("SELECT id, name, description, tag, icon FROM clans")

	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		nc := clanLbSingle{}
		err = rows.Scan(&nc.ID, &nc.Name, &nc.Description, &nc.Tag, &nc.Icon)
		if err != nil {
			md.Err(err)
		}
		nc.ChosenMode.PP = 0
		r.Clans = append(r.Clans, nc)
	}
	if err := rows.Err(); err != nil {
		md.Err(err)
	}
	r.ResponseBase.Code = 200

	mode := common.Int(md.Query("m"))
	rx := common.Int(md.Query("rx"))

	stats, err := loadClanStats(md, rx, mode)
	if err != nil {
		md.Err(err)
		return Err500
	}
	for i := range r.Clans {
		r.Clans[i].ChosenMode = stats[r.Clans[i].ID]
	}

	sort.Slice(r.Clans, func(i, j int) bool {
		return r.Clans[i].ChosenMode.PP > r.Clans[j].ChosenMode.PP
	})

	for i := 0; i < len(r.Clans); i++ {
		r.Clans[i].Rank = i + 1
	}

	start := p * l
	if start > len(r.Clans) {
		start = len(r.Clans)
	}
	end := start + l
	if end > len(r.Clans) {
		end = len(r.Clans)
	}
	r.Clans = r.Clans[start:end]
	return r
}

func TotalClanStatsGET(md common.MethodData) common.CodeMessager {
	var (
		r    megaStats
		rows *sql.Rows
		err  error
	)
	rows, err = md.DB.Query("SELECT id, name, description, icon FROM clans")

	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		nc := clanLbSingle{}
		err = rows.Scan(&nc.ID, &nc.Name, &nc.Description, &nc.Icon)
		if err != nil {
			md.Err(err)
		}
		nc.ChosenMode.PP = 0
		r.Clans = append(r.Clans, nc)
	}
	if err := rows.Err(); err != nil {
		md.Err(err)
	}
	r.ResponseBase.Code = 200

	id := common.Int(md.Query("id"))
	if id == 0 {
		return ErrMissingField("id")
	}

	m := common.Int(md.Query("m"))
	rx := common.Int(md.Query("rx"))

	stats, err := loadClanStats(md, rx, m)
	if err != nil {
		md.Err(err)
		return Err500
	}
	for i := range r.Clans {
		r.Clans[i].ChosenMode = stats[r.Clans[i].ID]
	}

	sort.Slice(r.Clans, func(i, j int) bool {
		return r.Clans[i].ChosenMode.PP > r.Clans[j].ChosenMode.PP
	})

	for i := 0; i < len(r.Clans); i++ {
		r.Clans[i].Rank = i + 1
	}
	b := totalStats{}
	for i := 0; i < len(r.Clans); i++ {
		if r.Clans[i].ID == id {
			b.ClanID = id
			b.ChosenMode.PP = r.Clans[i].ChosenMode.PP
			b.ChosenMode.RankedScore = r.Clans[i].ChosenMode.RankedScore
			b.ChosenMode.TotalScore = r.Clans[i].ChosenMode.TotalScore
			b.ChosenMode.PlayCount = r.Clans[i].ChosenMode.PlayCount
			b.ChosenMode.ReplaysWatched = r.Clans[i].ChosenMode.ReplaysWatched
			b.ChosenMode.TotalHits = r.Clans[i].ChosenMode.TotalHits
			b.Rank = r.Clans[i].Rank
			b.Code = 200
		}
	}

	return b
}

type isClanData struct {
	Clan  int `json:"clan"`
	User  int `json:"user"`
	Perms int `json:"perms"`
}

type isClan struct {
	common.ResponseBase
	Clan isClanData `json:"clan"`
}

func IsInClanGET(md common.MethodData) common.CodeMessager {
	ui := md.Query("uid")

	if ui == "0" {
		return ErrMissingField("uid")
	}

	var r isClan
	rows, err := md.DB.Query("SELECT user, clan, perms FROM user_clans WHERE user = ?", ui)

	if err != nil {
		md.Err(err)
		return Err500
	}

	defer rows.Close()
	for rows.Next() {
		nc := isClanData{}
		err = rows.Scan(&nc.User, &nc.Clan, &nc.Perms)
		if err != nil {
			md.Err(err)
		}
		r.Clan = nc
	}
	if err := rows.Err(); err != nil {
		md.Err(err)
	}
	r.ResponseBase.Code = 200
	return r
}

type imFoolish struct {
	common.ResponseBase
	Invite string `json:"invite"`
}
type adminClan struct {
	Id    int `json:"user"`
	Perms int `json:"perms"`
}

func ClanInviteGET(md common.MethodData) common.CodeMessager {
	// big perms check lol ok
	n := common.Int(md.Query("id"))
	adminFoolish := adminClan{}

	var r imFoolish
	var clan int
	// get user clan, then get invite
	md.DB.QueryRow("SELECT user, clan, perms FROM user_clans WHERE user = ? LIMIT 1", n).Scan(&adminFoolish.Id, &clan, &adminFoolish.Perms)
	if adminFoolish.Perms < 8 || adminFoolish.Id != md.ID() {
		return common.SimpleResponse(500, "You are not the admin of the clan")
	}
	if err := md.DB.QueryRow("SELECT invite FROM clans_invites WHERE clan = ? LIMIT 1", clan).Scan(&r.Invite); err != nil {
		md.Err(err)
	}
	return r
}

const clanMembersSelectBase = `SELECT users.id, users.username, users.register_datetime, users.privileges,
	latest_activity, user_profiles.username_aka,

	users.country, COALESCE(users.name_decoration, '') AS name_decoration, user_profiles.user_color,
	std.ranked_score AS ranked_score_std, std.total_score AS total_score_std, std.pp AS pp_std,
	std.playcount AS playcount_std, std.replays_watched AS replays_watched_std, std.total_hits AS total_hits_std,
	taiko.ranked_score AS ranked_score_taiko, taiko.total_score AS total_score_taiko, taiko.pp AS pp_taiko,
	taiko.playcount AS playcount_taiko, taiko.replays_watched AS replays_watched_taiko, taiko.total_hits AS total_hits_taiko

FROM user_clans uc
INNER JOIN users
ON users.id = uc.user
INNER JOIN user_profiles ON user_profiles.user_id = uc.user
INNER JOIN user_stats std ON std.user_id = uc.user AND std.client = 0 AND std.variant = 0 AND std.mode = 0
INNER JOIN user_stats taiko ON taiko.user_id = uc.user AND taiko.client = 0 AND taiko.variant = 0 AND taiko.mode = 1
WHERE clan = ?%s
ORDER BY id ASC `

// ClanMembersGET retrieves the people who are in a certain clan. If r
// (perms) is given, only members with that permission level are returned.
func ClanMembersGET(md common.MethodData) common.CodeMessager {
	i := common.Int(md.Query("id"))
	if i == 0 {
		return ErrMissingField("id")
	}

	var members clanMembersData
	var err error
	if r := common.Int(md.Query("r")); r == 0 {
		err = md.DB.Select(&members.Members, fmt.Sprintf(clanMembersSelectBase, ""), i)
	} else {
		err = md.DB.Select(&members.Members, fmt.Sprintf(clanMembersSelectBase, " AND perms = ?"), i, r)
	}
	if err != nil {
		md.Err(err)
		return Err500
	}

	members.Code = 200
	return members
}

// Zunhapan likes this.
