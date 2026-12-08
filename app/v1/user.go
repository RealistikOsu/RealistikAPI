// Package v1 implements the first version of the Ripple API.
package v1

import (
	"database/sql"
	"strconv"
	"strings"
	"unicode"

	"github.com/RealistikOsu/RealistikAPI/common"
	"github.com/jmoiron/sqlx"
)

type userData struct {
	ID             int                  `json:"id"`
	Username       string               `json:"username"`
	UsernameAKA    string               `json:"username_aka"`
	RegisteredOn   common.UnixTimestamp `json:"registered_on"`
	Privileges     uint64               `json:"privileges"`
	LatestActivity common.UnixTimestamp `json:"latest_activity"`
	Country        string               `json:"country"`
	Coins          int                  `json:"coins"`
	NameDecoration string               `json:"name_decoration"`
}

const userFields = `SELECT users.id, users.username, register_datetime, users.privileges,
	latest_activity, user_profiles.username_aka,
	users.country, users.coins
FROM users
INNER JOIN user_profiles
ON users.id=user_profiles.user_id
`

// UsersGET is the API handler for GET /users
func UsersGET(md common.MethodData) common.CodeMessager {
	shouldRet, whereClause, param := whereClauseUser(md, "users")
	if shouldRet != nil {
		return userPutsMulti(md)
	}

	query := userFields + `
WHERE ` + whereClause + ` AND ` + md.User.OnlyUserPublic(true) + `
LIMIT 1`
	return userPutsSingle(md, md.DB.QueryRowx(query, param))
}

type userPutsSingleUserData struct {
	common.ResponseBase
	userData
}

func userPutsSingle(md common.MethodData, row *sqlx.Row) common.CodeMessager {
	var err error
	var user userPutsSingleUserData

	err = row.StructScan(&user.userData)
	switch {
	case err == sql.ErrNoRows:
		return common.SimpleResponse(404, "No such user was found!")
	case err != nil:
		md.Err(err)
		return Err500
	}

	user.Code = 200
	return user
}

type userPutsMultiUserData struct {
	common.ResponseBase
	Users []userData `json:"users"`
}

func userPutsMulti(md common.MethodData) common.CodeMessager {
	pm := md.Ctx.Request.URI().QueryArgs().PeekMulti
	// query composition
	wh := common.
		Where("users.username_safe = ?", common.SafeUsername(md.Query("nname"))).
		Where("users.id = ?", md.Query("iid")).
		Where("users.privileges = ?", md.Query("privileges")).
		Where("users.privileges & ? > 0", md.Query("has_privileges")).
		Where("users.privileges & ? = 0", md.Query("has_not_privileges")).
		Where("users.country = ?", md.Query("country")).
		Where("user_profiles.username_aka = ?", md.Query("name_aka")).
		Where("privileges_groups.name = ?", md.Query("privilege_group")).
		In("users.id", pm("ids")...).
		In("users.username_safe", safeUsernameBulk(pm("names"))...).
		In("user_profiles.username_aka", pm("names_aka")...).
		In("users.country", pm("countries")...)

	var extraJoin string
	if md.Query("privilege_group") != "" {
		extraJoin = " LEFT JOIN privileges_groups ON users.privileges & privileges_groups.privileges = privileges_groups.privileges "
	}

	query := userFields + extraJoin + wh.ClauseSafe() + " AND " + md.User.OnlyUserPublic(true) +
		" " + common.Sort(md, common.SortConfiguration{
		Allowed: []string{
			"id",
			"username",
			"privileges",
			"donor_expire",
			"latest_activity",
			"silence_end",
		},
		Default: "id ASC",
		Table:   "users",
	}) +
		" " + common.Paginate(md.Query("p"), md.Query("l"), 100)

	// query execution
	rows, err := md.DB.Queryx(query, wh.Params...)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	var r userPutsMultiUserData
	for rows.Next() {
		var u userData
		err := rows.StructScan(&u)
		if err != nil {
			md.Err(err)
			continue
		}
		r.Users = append(r.Users, u)
	}
	r.Code = 200
	return r
}

// UserSelfGET is a shortcut for /users/id/self. (/users/self)
func UserSelfGET(md common.MethodData) common.CodeMessager {
	md.Ctx.Request.URI().SetQueryString("id=self")
	return UsersGET(md)
}

func safeUsernameBulk(us [][]byte) [][]byte {
	for _, u := range us {
		for idx, v := range u {
			if v == ' ' {
				u[idx] = '_'
				continue
			}
			u[idx] = byte(unicode.ToLower(rune(v)))
		}
	}
	return us
}

type whatIDResponse struct {
	common.ResponseBase
	ID int `json:"id"`
}

// UserWhatsTheIDGET is an API request that only returns an user's ID.
func UserWhatsTheIDGET(md common.MethodData) common.CodeMessager {
	var (
		r          whatIDResponse
		privileges uint64
	)
	err := md.DB.QueryRow("SELECT id, privileges FROM users WHERE username_safe = ? LIMIT 1", common.SafeUsername(md.Query("name"))).Scan(&r.ID, &privileges)
	if err != nil || ((privileges&uint64(common.UserPrivilegePublic)) == 0 &&
		(md.User.UserPrivileges&common.AdminPrivilegeManageUsers == 0)) {
		return common.SimpleResponse(404, "That user could not be found!")
	}
	r.Code = 200
	return r
}

type modeData struct {
	RankedScore            uint64  `json:"ranked_score"`
	TotalScore             uint64  `json:"total_score"`
	PlayCount              int     `json:"playcount"`
	PlayTime               int     `json:"play_time"`
	ReplaysWatched         int     `json:"replays_watched"`
	TotalHits              int     `json:"total_hits"`
	Level                  float64 `json:"level"`
	Accuracy               float64 `json:"accuracy"`
	PP                     int     `json:"pp"`
	MaxCombo               int     `json:"max_combo"`
	GlobalLeaderboardRank  *int    `json:"global_leaderboard_rank"`
	CountryLeaderboardRank *int    `json:"country_leaderboard_rank"`
}
type userStats struct {
	STD   modeData `json:"std"`
	Taiko modeData `json:"taiko"`
	CTB   modeData `json:"ctb"`
	Mania modeData `json:"mania"`
}

type generalStats struct {
	Vanilla   userStats `json:"vn"`
	Relax     userStats `json:"rx"`
	Autopilot userStats `json:"ap"`
}

func (g *generalStats) at(variant, mode int) *modeData {
	s := [...]*userStats{&g.Vanilla, &g.Relax, &g.Autopilot}[variant]
	return [...]*modeData{&s.STD, &s.Taiko, &s.CTB, &s.Mania}[mode]
}

// loadUserStats fills in a player's stable stats. Relax has no mania and autopilot is osu! only, so those stay empty.
func loadUserStats(db *sqlx.DB, stats *generalStats, user int) error {
	rows, err := db.Query(`SELECT variant, mode, ranked_score, total_score, playcount, playtime,
	replays_watched, total_hits, accuracy, pp, max_combo
FROM user_stats
WHERE user_id = ? AND client = 0`, user)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var variant, mode int
		var m modeData
		err := rows.Scan(
			&variant, &mode, &m.RankedScore, &m.TotalScore, &m.PlayCount, &m.PlayTime,
			&m.ReplaysWatched, &m.TotalHits, &m.Accuracy, &m.PP, &m.MaxCombo,
		)
		if err != nil {
			return err
		}
		*stats.at(variant, mode) = m
	}

	// Relax and autopilot have always reported the vanilla play time.
	for mode := range modeNames {
		playTime := stats.at(0, mode).PlayTime
		stats.at(1, mode).PlayTime = playTime
		stats.at(2, mode).PlayTime = playTime
	}
	return rows.Err()
}

type userFullResponse struct {
	common.ResponseBase
	userData
	PastUsernames []string              `json:"past_usernames"`
	Stats         generalStats          `json:"stats"`
	PlayStyle     int                   `json:"play_style"`
	FavouriteMode int                   `json:"favourite_mode"`
	Badges        []singleBadge         `json:"badges"`
	Clan          singleClan            `json:"clan"`
	CustomBadge   *singleBadge          `json:"custom_badge"`
	SilenceInfo   silenceInfo           `json:"silence_info"`
	CMNotes       *string               `json:"cm_notes,omitempty"`
	BanDate       *common.UnixTimestamp `json:"ban_date,omitempty"`
	Email         string                `json:"email,omitempty"`
}
type silenceInfo struct {
	Reason string               `json:"reason"`
	End    common.UnixTimestamp `json:"end"`
}
type userNotFullResponse struct {
	Id                  int                  `json:"id"`
	Username            string               `json:"username"`
	UsernameAKA         string               `json:"username_aka"`
	RegisteredOn        common.UnixTimestamp `json:"registered_on"`
	Privileges          uint64               `json:"privileges"`
	LatestActivity      common.UnixTimestamp `json:"latest_activity"`
	Country             string               `json:"country"`
	NameDecoration      string               `json:"name_decoration"`
	UserColor           string               `json:"user_color"`
	RankedScoreStd      uint64               `json:"ranked_score_std"`
	TotalScoreStd       uint64               `json:"total_score_std"`
	PlaycountStd        int                  `json:"playcount_std"`
	ReplaysWatchedStd   int                  `json:"replays_watched_std"`
	TotalHitsStd        int                  `json:"total_hits_std"`
	PpStd               int                  `json:"pp_std"`
	RankedScoreTaiko    uint64               `json:"ranked_score_taiko"`
	TotalScoreTaiko     uint64               `json:"total_score_taiko"`
	PlaycountTaiko      int                  `json:"playcount_taiko"`
	ReplaysWatchedTaiko int                  `json:"replays_watched_taiko"`
	TotalHitsTaiko      int                  `json:"total_hits_taiko"`
	PpTaiko             int                  `json:"pp_taiko"`
	RankedScoreCtb      uint64               `json:"ranked_score_ctb"`
	TotalScoreCtb       uint64               `json:"total_score_ctb"`
	PlaycountCtb        int                  `json:"playcount_ctb"`
	ReplaysWatchedCtb   int                  `json:"replays_watched_ctb"`
	TotalHitsCtb        int                  `json:"total_hits_ctb"`
	PpCtb               int                  `json:"pp_ctb"`
	RankedScoreMania    uint64               `json:"ranked_score_mania"`
	TotalScoreMania     uint64               `json:"total_score_mania"`
	PlaycountMania      int                  `json:"playcount_mania"`
	ReplaysWatchedMania int                  `json:"replays_watched_mania"`
	TotalHitsMania      int                  `json:"total_hits_mania"`
	PpMania             int                  `json:"pp_mania"`
	// STD       clappedModeData  `json:"std"`
	// Taiko     clappedModeData  `json:"taiko"`
	// CTB       clappedModeData  `json:"ctb"`
	// Mania     clappedModeData  `json:"mania"`
}

// UserFullGET gets all of an user's information, with one exception: their userpage.
func UserFullGET(md common.MethodData) common.CodeMessager {
	shouldRet, whereClause, param := whereClauseUser(md, "users")
	if shouldRet != nil {
		return *shouldRet
	}

	query := `
SELECT
	users.id, users.username, users.register_datetime, users.privileges, users.latest_activity, users.coins,
	user_profiles.username_aka, users.country, user_profiles.play_style, user_profiles.favourite_mode,
	user_profiles.custom_badge_icon, user_profiles.custom_badge_name, user_profiles.can_custom_badge,
	user_profiles.show_custom_badge,

	users.silence_reason, users.silence_end,
	users.notes, users.ban_datetime, users.email
FROM users
LEFT JOIN user_profiles
ON users.id=user_profiles.user_id
WHERE ` + whereClause + ` AND ` + md.User.OnlyUserPublic(true) + `
LIMIT 1
`

	r := userFullResponse{}
	var (
		b    singleBadge
		can  bool
		show bool
	)
	err := md.DB.QueryRow(query, param).Scan(
		&r.ID, &r.Username, &r.RegisteredOn, &r.Privileges, &r.LatestActivity, &r.Coins,

		&r.UsernameAKA, &r.Country,
		&r.PlayStyle, &r.FavouriteMode,

		&b.Icon, &b.Name, &can, &show,

		&r.SilenceInfo.Reason, &r.SilenceInfo.End,
		&r.CMNotes, &r.BanDate, &r.Email,
	)
	switch {
	case err == sql.ErrNoRows:
		return common.SimpleResponse(404, "That user could not be found!")
	case err != nil:
		md.Err(err)
		return Err500
	}

	if err := loadUserStats(md.DB, &r.Stats, r.ID); err != nil {
		md.Err(err)
		return Err500
	}

	can = can && show && common.UserPrivileges(r.Privileges)&common.UserPrivilegeDonor > 0
	if can && (b.Name != "" || b.Icon != "") {
		r.CustomBadge = &b
	}

	fillUserLevelsAndRanks(md.R, &r.Stats, r.ID, r.Country)

	if rows, err := md.DB.Query("SELECT b.id, b.name, b.icon FROM user_badges ub "+
		"LEFT JOIN badges b ON ub.badge = b.id WHERE user = ?", r.ID); err != nil {
		md.Err(err)
	} else {
		for rows.Next() {
			var badge singleBadge
			if err := rows.Scan(&badge.ID, &badge.Name, &badge.Icon); err != nil {
				md.Err(err)
				continue
			}
			r.Badges = append(r.Badges, badge)
		}
		rows.Close()
	}

	if md.User.TokenPrivileges&common.PrivilegeManageUser == 0 {
		r.CMNotes = nil
		r.BanDate = nil
		r.Email = ""
	}

	if rows, err := md.DB.Query("SELECT c.id, c.name, c.description, c.tag, c.icon FROM user_clans uc "+
		"LEFT JOIN clans c ON uc.clan = c.id WHERE user = ?", r.ID); err != nil {
		md.Err(err)
	} else {
		for rows.Next() {
			var clan singleClan
			if err := rows.Scan(&clan.ID, &clan.Name, &clan.Description, &clan.Tag, &clan.Icon); err != nil {
				md.Err(err)
				continue
			}
			r.Clan = clan
		}
		rows.Close()
	}

	if rows, err := md.DB.Query("SELECT username FROM user_name_history WHERE user_id = ?", r.ID); err != nil {
		md.Err(err)
	} else {
		for rows.Next() {
			var pastName string
			if err := rows.Scan(&pastName); err != nil {
				md.Err(err)
				continue
			}

			if pastName == r.Username { // don't show current username in past names
				continue
			}

			r.PastUsernames = append(r.PastUsernames, pastName)
		}
		rows.Close()
	}

	r.Code = 200
	return r
}

type userpageResponse struct {
	common.ResponseBase
	Userpage *string `json:"userpage"`
}

// UserUserpageGET gets an user's userpage, as in the customisable thing.
func UserUserpageGET(md common.MethodData) common.CodeMessager {
	shouldRet, whereClause, param := whereClauseUser(md, "users")
	if shouldRet != nil {
		return *shouldRet
	}
	var r userpageResponse
	err := md.DB.QueryRow("SELECT userpage_content FROM users "+
		"INNER JOIN user_profiles ON user_profiles.user_id = users.id WHERE "+whereClause+" LIMIT 1", param).Scan(&r.Userpage)
	switch {
	case err == sql.ErrNoRows:
		return common.SimpleResponse(404, "No such user!")
	case err != nil:
		md.Err(err)
		return Err500
	}
	if r.Userpage == nil {
		r.Userpage = new(string)
	}
	r.Code = 200
	return r
}

// UserSelfUserpagePOST allows to change the current user's userpage.
func UserSelfUserpagePOST(md common.MethodData) common.CodeMessager {
	var d struct {
		Data *string `json:"data"`
	}
	md.Unmarshal(&d)
	if d.Data == nil {
		return ErrMissingField("data")
	}
	cont := common.SanitiseString(*d.Data)
	_, err := md.DB.Exec("UPDATE user_profiles SET userpage_content = ? WHERE user_id = ? LIMIT 1", cont, md.ID())
	if err != nil {
		md.Err(err)
	}
	md.Ctx.URI().SetQueryString("id=self")
	return UserUserpageGET(md)
}

func whereClauseUser(md common.MethodData, tableName string) (*common.CodeMessager, string, interface{}) {
	switch {
	case md.Query("id") == "self":
		return nil, tableName + ".id = ?", md.ID()
	case md.Query("id") != "":
		id, err := strconv.Atoi(md.Query("id"))
		if err != nil {
			a := common.SimpleResponse(400, "please pass a valid user ID")
			return &a, "", nil
		}
		return nil, tableName + ".id = ?", id
	case md.Query("name") != "":
		return nil, tableName + ".username_safe = ?", common.SafeUsername(md.Query("name"))
	}
	a := common.SimpleResponse(400, "you need to pass either querystring parameters name or id")
	return &a, "", nil
}

type userLookupResponse struct {
	common.ResponseBase
	Users []lookupUser `json:"users"`
}
type lookupUser struct {
	ID             int    `json:"id"`
	Username       string `json:"username"`
	NameDecoration string `json:"name_decoration"`
}

var likeEscaper = strings.NewReplacer(
	"%", "\\%",
	"_", "\\_",
	"\\", "\\\\",
)

// UserLookupGET does a quick lookup of users beginning with the passed
// querystring value name.
func UserLookupGET(md common.MethodData) common.CodeMessager {
	name := likeEscaper.Replace(common.SafeUsername(md.Query("name")))
	if name == "" {
		return common.SimpleResponse(400, "please provide an username to start searching")
	}
	name = "%" + name + "%"

	var email string
	if md.User.TokenPrivileges&common.PrivilegeManageUser != 0 &&
		strings.Contains(md.Query("name"), "@") {
		email = md.Query("name")
	}

	rows, err := md.DB.Query("SELECT users.id, users.username, COALESCE(users.name_decoration, '') FROM users WHERE "+
		"(username_safe LIKE ? OR email = ?) AND "+
		md.User.OnlyUserPublic(true)+" LIMIT 25", name, email)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()

	var r userLookupResponse
	for rows.Next() {
		var l lookupUser
		err := rows.Scan(&l.ID, &l.Username, &l.NameDecoration)
		if err != nil {
			continue // can't be bothered to handle properly
		}
		r.Users = append(r.Users, l)
	}

	r.Code = 200
	return r
}
